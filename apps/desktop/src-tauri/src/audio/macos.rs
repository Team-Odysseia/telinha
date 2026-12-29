//! macOS: process taps do Core Audio (14.2+), via o shim em macos.m.
use std::ffi::{CStr, CString, c_char, c_int, c_void};

use anyhow::{Result, anyhow};

use super::{AudioApp, Sink};

type AudioCb = extern "C" fn(*mut c_void, *const f32, u32, u32, f64);
type AppCb = extern "C" fn(*mut c_void, *const c_char, *const c_char, c_int);

unsafe extern "C" {
    fn telinha_list_apps(cb: AppCb, ctx: *mut c_void);
    fn telinha_window_bundle(window_id: u32, out: *mut c_char, len: c_int) -> c_int;
    fn telinha_tap_start(
        include: c_int,
        patterns: *const *const c_char,
        count: c_int,
        cb: AudioCb,
        ctx: *mut c_void,
        err: *mut c_char,
        errlen: c_int,
    ) -> *mut c_void;
    fn telinha_tap_stop(handle: *mut c_void);
    fn telinha_matching(patterns: *const *const c_char, count: c_int, out: *mut u32, max: c_int) -> c_int;
}

/// Processos de áudio que casam com os padrões (muda quando um app abre ou fecha).
pub fn fingerprint(_include: bool, patterns: &[String]) -> Vec<u32> {
    let cpats: Vec<CString> = patterns.iter().filter_map(|p| CString::new(p.as_str()).ok()).collect();
    let ptrs: Vec<*const c_char> = cpats.iter().map(|c| c.as_ptr()).collect();
    let mut out = [0u32; 256];
    let n = unsafe { telinha_matching(ptrs.as_ptr(), ptrs.len() as c_int, out.as_mut_ptr(), out.len() as c_int) };
    out[..n.max(0) as usize].to_vec()
}

extern "C" fn on_app(ctx: *mut c_void, id: *const c_char, name: *const c_char, playing: c_int) {
    let out = unsafe { &mut *(ctx as *mut Vec<AudioApp>) };
    let s = |p: *const c_char| unsafe { CStr::from_ptr(p) }.to_string_lossy().into_owned();
    out.push(AudioApp { id: s(id), name: s(name), playing: playing != 0 });
}

pub fn list_apps() -> Vec<AudioApp> {
    let mut out: Vec<AudioApp> = Vec::new();
    unsafe { telinha_list_apps(on_app, &mut out as *mut _ as *mut c_void) };
    out
}

pub fn window_app(window_id: &str) -> Option<String> {
    let id: u32 = window_id.parse().ok()?;
    let mut buf = [0 as c_char; 256];
    if unsafe { telinha_window_bundle(id, buf.as_mut_ptr(), buf.len() as c_int) } != 0 {
        return None;
    }
    Some(unsafe { CStr::from_ptr(buf.as_ptr()) }.to_string_lossy().into_owned())
}

extern "C" fn on_audio(ctx: *mut c_void, data: *const f32, frames: u32, channels: u32, rate: f64) {
    let sink = unsafe { &*(ctx as *const Sink) };
    let samples = unsafe { std::slice::from_raw_parts(data, (frames * channels) as usize) };
    sink(samples, channels as usize, rate);
}

struct Handle(*mut c_void, *mut Sink);
unsafe impl Send for Handle {}

pub fn start(include: bool, patterns: &[String], sink: Sink) -> Result<Box<dyn FnOnce() + Send>> {
    let cpats: Vec<CString> = patterns.iter().filter_map(|p| CString::new(p.as_str()).ok()).collect();
    let ptrs: Vec<*const c_char> = cpats.iter().map(|c| c.as_ptr()).collect();
    let ctx = Box::into_raw(Box::new(sink));
    let mut err = [0 as c_char; 256];
    let h = unsafe {
        telinha_tap_start(
            include as c_int,
            ptrs.as_ptr(),
            ptrs.len() as c_int,
            on_audio,
            ctx as *mut c_void,
            err.as_mut_ptr(),
            err.len() as c_int,
        )
    };
    if h.is_null() {
        drop(unsafe { Box::from_raw(ctx) });
        return Err(anyhow!("{}", unsafe { CStr::from_ptr(err.as_ptr()) }.to_string_lossy()));
    }
    let handle = Handle(h, ctx);
    Ok(Box::new(move || {
        let handle = handle;
        unsafe {
            telinha_tap_stop(handle.0);
            drop(Box::from_raw(handle.1));
        }
    }))
}
