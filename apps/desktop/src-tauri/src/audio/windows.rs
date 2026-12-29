//! Windows: loopback de processo do WASAPI (Windows 10 2004+).
//!
//! - Apps: um loopback "incluir a árvore" por app escolhido (jogos e navegadores
//!   tocam em processos filhos), misturados.
//! - Sistema menos apps de voz: com um app de voz aberto (o caso comum), um
//!   loopback "excluir a árvore" dele, que é o recurso nativo. Com dois ou mais,
//!   o Windows não exclui vários de uma vez: captura cada sessão de áudio que não
//!   é de voz e mistura. Se isso falhar, exclui só o primeiro (o Discord, se
//!   estiver aberto).
use std::collections::{HashMap, HashSet, VecDeque};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use anyhow::{Result, anyhow};
use wasapi::{AudioClient, DeviceEnumerator, Direction, SampleType, SessionState, StreamMode, WaveFormat};
use windows::Win32::Foundation::{CloseHandle, HWND};
use windows::Win32::System::Diagnostics::ToolHelp::{
    CreateToolhelp32Snapshot, PROCESSENTRY32W, Process32FirstW, Process32NextW, TH32CS_SNAPPROCESS,
};
use windows::Win32::UI::WindowsAndMessaging::GetWindowThreadProcessId;

use super::convert::RATE;
use super::{AudioApp, Sink};

const CH: usize = 2;
/// Quanto cada entrada acumula antes de entrar na mistura (absorve o jitter).
const PRIME: usize = 3 * 480 * CH;
/// Acima disso a entrada está atrasada: descarta o mais antigo.
const MAX_QUEUE: usize = 20 * 480 * CH;

struct Proc {
    pid: u32,
    parent: u32,
    exe: String,
}

fn processes() -> Vec<Proc> {
    let mut out = Vec::new();
    unsafe {
        let Ok(snap) = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0) else { return out };
        let mut e = PROCESSENTRY32W { dwSize: size_of::<PROCESSENTRY32W>() as u32, ..Default::default() };
        let mut ok = Process32FirstW(snap, &mut e).is_ok();
        while ok {
            let len = e.szExeFile.iter().position(|&c| c == 0).unwrap_or(e.szExeFile.len());
            out.push(Proc { pid: e.th32ProcessID, parent: e.th32ParentProcessID, exe: String::from_utf16_lossy(&e.szExeFile[..len]) });
            ok = Process32NextW(snap, &mut e).is_ok();
        }
        let _ = CloseHandle(snap);
    }
    out
}

/// Apps de voz: parte do nome (ex.: "discord" pega DiscordPTB.exe).
fn matches(exe: &str, patterns: &[String]) -> bool {
    let e = exe.to_lowercase();
    patterns.iter().any(|p| !p.trim().is_empty() && e.contains(&p.trim().to_lowercase()))
}

/// Apps escolhidos: o nome exato do executável (vem da lista ou da janela).
fn is_app(exe: &str, apps: &[String]) -> bool {
    apps.iter().any(|a| a.trim().eq_ignore_ascii_case(exe))
}

/// O processo tem um descendente entre `targets`?
fn has_descendant(pid: u32, procs: &[Proc], targets: &HashSet<u32>) -> bool {
    let parent: HashMap<u32, u32> = procs.iter().map(|p| (p.pid, p.parent)).collect();
    targets.iter().any(|&t| {
        let mut cur = t;
        for _ in 0..32 {
            match parent.get(&cur) {
                Some(&pp) if pp != 0 && pp != cur => {
                    if pp == pid {
                        return true;
                    }
                    cur = pp;
                }
                _ => break,
            }
        }
        false
    })
}

/// Processos escolhidos cujo pai não foi escolhido: o loopback da árvore pega os filhos.
fn roots(procs: &[Proc], chosen: &HashSet<u32>) -> Vec<u32> {
    let parent: HashMap<u32, u32> = procs.iter().map(|p| (p.pid, p.parent)).collect();
    chosen
        .iter()
        .copied()
        .filter(|pid| {
            // Sobe até 32 níveis procurando um ancestral também escolhido.
            let mut cur = *pid;
            for _ in 0..32 {
                match parent.get(&cur) {
                    Some(&pp) if pp != 0 && pp != cur => {
                        if chosen.contains(&pp) {
                            return false;
                        }
                        cur = pp;
                    }
                    _ => break,
                }
            }
            true
        })
        .collect()
}

#[allow(deprecated)]
fn mta() -> wasapi::HRESULT {
    wasapi::initialize_mta()
}

fn app_name(exe: &str) -> String {
    exe.strip_suffix(".exe").or_else(|| exe.strip_suffix(".EXE")).unwrap_or(exe).to_string()
}

/// Processos com sessão de áudio na saída padrão: (pid, tocando agora).
fn sessions() -> Result<Vec<(u32, bool)>> {
    let _ = mta();
    let dev = DeviceEnumerator::new()?.get_default_device(Direction::Render)?;
    let en = dev.get_iaudiosessionmanager()?.get_audiosessionenumerator()?;
    let mut out = Vec::new();
    for s in &en {
        let Ok(s) = s else { continue };
        let Ok(pid) = s.get_process_id() else { continue };
        if pid == 0 {
            continue; // sons do sistema
        }
        out.push((pid, matches!(s.get_state(), Ok(SessionState::Active))));
    }
    Ok(out)
}

pub fn list_apps() -> Vec<AudioApp> {
    let procs = processes();
    let exe: HashMap<u32, &str> = procs.iter().map(|p| (p.pid, p.exe.as_str())).collect();
    let me = std::process::id();
    let mut apps: HashMap<String, AudioApp> = HashMap::new();
    for (pid, playing) in sessions().unwrap_or_default() {
        if pid == me {
            continue;
        }
        let Some(name) = exe.get(&pid) else { continue };
        let id = name.to_lowercase();
        let e = apps.entry(id.clone()).or_insert_with(|| AudioApp { id, name: app_name(name), playing: false });
        e.playing |= playing;
    }
    apps.into_values().collect()
}

pub fn window_app(window_id: &str) -> Option<String> {
    let hwnd: isize = window_id.parse().ok()?;
    let mut pid = 0u32;
    unsafe { GetWindowThreadProcessId(HWND(hwnd as *mut _), Some(&mut pid)) };
    if pid == 0 {
        return None;
    }
    processes().into_iter().find(|p| p.pid == pid).map(|p| p.exe.to_lowercase())
}

/// Um loopback de processo: entrega f32 estéreo 48 kHz até `stop`.
fn loopback(pid: u32, include_tree: bool, stop: Arc<AtomicBool>, mut out: impl FnMut(&[f32]) + Send + 'static) -> Result<JoinHandle<()>> {
    let (ready_tx, ready_rx) = std::sync::mpsc::channel::<Result<()>>();
    // Se a ativação demorar demais, a thread é abandonada e precisa parar sozinha.
    let abandoned = Arc::new(AtomicBool::new(false));
    let gave_up = abandoned.clone();
    let t = std::thread::Builder::new().name("telinha-loopback".into()).spawn(move || {
        let mut run = || -> Result<()> {
            let _ = mta();
            let mut client = AudioClient::new_application_loopback_client(pid, include_tree).join()?;
            let fmt = WaveFormat::new(32, 32, SampleType::Float, RATE as usize, CH, None);
            client.initialize_client(&fmt, Direction::Capture, StreamMode::EventsShared { autoconvert: true, buffer_duration_hns: 200_000 }, None)?;
            let h = client.set_get_eventhandle()?;
            let cap = client.get_audiocaptureclient()?;
            client.start_stream()?;
            let _ = ready_tx.send(Ok(()));
            let mut bytes: VecDeque<u8> = VecDeque::new();
            let mut floats: Vec<f32> = Vec::new();
            while !stop.load(Ordering::SeqCst) && !gave_up.load(Ordering::SeqCst) {
                if h.wait_for_event(200).is_err() {
                    continue;
                }
                // Lê todos os pacotes acumulados, não só um por evento.
                while cap.get_next_packet_size()?.unwrap_or(0) > 0 {
                    cap.read_from_device_to_deque(&mut bytes)?;
                }
                let usable = bytes.len() / (4 * CH) * (4 * CH);
                if usable == 0 {
                    continue;
                }
                floats.clear();
                let (a, b) = bytes.as_slices();
                let mut buf = [0u8; 4];
                let mut k = 0;
                for &byte in a.iter().chain(b.iter()).take(usable) {
                    buf[k] = byte;
                    k += 1;
                    if k == 4 {
                        floats.push(f32::from_le_bytes(buf));
                        k = 0;
                    }
                }
                bytes.drain(..usable);
                out(&floats);
            }
            let _ = client.stop_stream();
            Ok(())
        };
        if let Err(e) = run() {
            log::warn!("loopback {pid}: {e}");
            let _ = ready_tx.send(Err(e));
        }
    })?;
    match ready_rx.recv_timeout(Duration::from_secs(5)) {
        Ok(Ok(())) => Ok(t),
        Ok(Err(e)) => Err(e),
        Err(_) => {
            abandoned.store(true, Ordering::SeqCst);
            Err(anyhow!("o áudio não começou"))
        }
    }
}

/// Mistura várias entradas num relógio de 10 ms.
struct Mixer {
    inputs: Mutex<Vec<(u32, Arc<Mutex<VecDeque<f32>>>, bool)>>,
}

impl Mixer {
    fn has(&self, pid: u32) -> bool {
        self.inputs.lock().unwrap().iter().any(|(p, _, _)| *p == pid)
    }

    fn tick(&self, block: &mut [f32]) {
        block.iter_mut().for_each(|x| *x = 0.0);
        for (_, q, primed) in self.inputs.lock().unwrap().iter_mut() {
            let mut q = q.lock().unwrap();
            while q.len() > MAX_QUEUE {
                q.pop_front();
            }
            if !*primed {
                if q.len() < PRIME {
                    continue;
                }
                *primed = true;
            }
            if q.len() < block.len() {
                *primed = false; // esvaziou: espera acumular de novo
                continue;
            }
            for x in block.iter_mut() {
                *x += q.pop_front().unwrap_or(0.0);
            }
        }
    }
}

fn push_to(q: &Arc<Mutex<VecDeque<f32>>>) -> impl FnMut(&[f32]) + Send + 'static {
    let q = q.clone();
    move |d: &[f32]| q.lock().unwrap().extend(d.iter().copied())
}

/// Mistura os loopbacks dados (e os que `refresh` acrescentar a cada 3 s).
fn mixed(initial: Vec<u32>, refresh: Option<Box<dyn Fn() -> Vec<u32> + Send>>, sink: Sink) -> Result<Box<dyn FnOnce() + Send>> {
    let stop = Arc::new(AtomicBool::new(false));
    let mixer = Arc::new(Mixer { inputs: Mutex::new(Vec::new()) });
    let threads: Arc<Mutex<Vec<JoinHandle<()>>>> = Arc::new(Mutex::new(Vec::new()));
    let add = {
        let (stop, mixer, threads) = (stop.clone(), mixer.clone(), threads.clone());
        move |pid: u32| -> Result<()> {
            if mixer.has(pid) {
                return Ok(());
            }
            let q = Arc::new(Mutex::new(VecDeque::new()));
            let t = loopback(pid, true, stop.clone(), push_to(&q))?;
            mixer.inputs.lock().unwrap().push((pid, q, false));
            threads.lock().unwrap().push(t);
            Ok(())
        }
    };
    let mut started = 0;
    for &pid in &initial {
        match add(pid) {
            Ok(()) => started += 1,
            Err(e) => log::warn!("áudio do processo {pid}: {e}"),
        }
    }
    if started == 0 && (!initial.is_empty() || refresh.is_none()) {
        stop.store(true, Ordering::SeqCst);
        return Err(anyhow!("não foi possível capturar o áudio dos apps"));
    }
    // Novas sessões entram por uma thread própria: ativar um loopback leva tempo
    // e não pode atrasar o relógio da mistura.
    let watcher = refresh.map(|r| {
        let stop = stop.clone();
        std::thread::spawn(move || {
            while !stop.load(Ordering::SeqCst) {
                for _ in 0..12 {
                    std::thread::sleep(Duration::from_millis(250));
                    if stop.load(Ordering::SeqCst) {
                        return;
                    }
                }
                for pid in r() {
                    if let Err(e) = add(pid) {
                        log::warn!("áudio do processo {pid}: {e}");
                    }
                }
            }
        })
    });
    let clock = {
        let (stop, mixer) = (stop.clone(), mixer.clone());
        std::thread::Builder::new().name("telinha-mixer".into()).spawn(move || {
            let mut block = vec![0f32; 480 * CH];
            let mut start = Instant::now();
            let mut n: u64 = 0;
            while !stop.load(Ordering::SeqCst) {
                mixer.tick(&mut block);
                sink(&block, CH, RATE as f64);
                n += 1;
                let due = start + Duration::from_millis(n * 10);
                let now = Instant::now();
                if let Some(w) = due.checked_duration_since(now) {
                    std::thread::sleep(w);
                } else if now - due > Duration::from_millis(100) {
                    // Muito atrasado (máquina ocupada): recomeça o relógio em vez de disparar em rajada.
                    start = now;
                    n = 0;
                }
            }
        })?
    };
    Ok(Box::new(move || {
        stop.store(true, Ordering::SeqCst);
        let _ = clock.join();
        if let Some(w) = watcher {
            let _ = w.join();
        }
        for t in threads.lock().unwrap().drain(..) {
            let _ = t.join();
        }
    }))
}

/// Sessões de áudio atuais que não são de apps de voz, já reduzidas às raízes.
fn non_voice_session_roots(exclude: &[String]) -> Vec<u32> {
    let procs = processes();
    let exe: HashMap<u32, &str> = procs.iter().map(|p| (p.pid, p.exe.as_str())).collect();
    let me = std::process::id();
    let voice: HashSet<u32> = procs.iter().filter(|p| matches(&p.exe, exclude)).map(|p| p.pid).collect();
    // A árvore de um processo inclui os filhos: um pai de app de voz (ex.: um
    // launcher) traria a call junto, então fica de fora.
    let chosen: HashSet<u32> = sessions()
        .unwrap_or_default()
        .into_iter()
        .map(|(pid, _)| pid)
        .filter(|pid| *pid != me && exe.get(pid).is_some_and(|e| !matches(e, exclude)))
        .filter(|pid| !has_descendant(*pid, &procs, &voice))
        .collect();
    roots(&procs, &chosen)
}

/// Raízes dos processos que importam: os apps escolhidos ou os apps de voz.
fn wanted_roots(procs: &[Proc], include: bool, patterns: &[String]) -> Vec<u32> {
    let matched: HashSet<u32> = procs
        .iter()
        .filter(|p| if include { is_app(&p.exe, patterns) } else { matches(&p.exe, patterns) })
        .map(|p| p.pid)
        .collect();
    let mut r = roots(procs, &matched);
    r.sort_unstable();
    r
}

/// Muda quando um app escolhido ou de voz abre, fecha ou reinicia.
pub fn fingerprint(include: bool, patterns: &[String]) -> Vec<u32> {
    wanted_roots(&processes(), include, patterns)
}

pub fn start(include: bool, patterns: &[String], sink: Sink) -> Result<Box<dyn FnOnce() + Send>> {
    let procs = processes();
    let matched_roots = wanted_roots(&procs, include, patterns);

    if include {
        if matched_roots.is_empty() {
            return Err(anyhow!("o app escolhido não está aberto"));
        }
        return mixed(matched_roots, None, sink);
    }

    // Sistema menos os apps de voz.
    let single = |pid: u32, sink: Sink| -> Result<Box<dyn FnOnce() + Send>> {
        let stop = Arc::new(AtomicBool::new(false));
        let t = loopback(pid, false, stop.clone(), move |d: &[f32]| sink(d, CH, RATE as f64))?;
        Ok(Box::new(move || {
            stop.store(true, Ordering::SeqCst);
            let _ = t.join();
        }))
    };
    // Apps de voz abertos, agrupados por nome (o Discord tem vários processos).
    let voice_apps: HashSet<String> =
        procs.iter().filter(|p| matched_roots.contains(&p.pid)).map(|p| p.exe.to_lowercase()).collect();
    if voice_apps.len() <= 1 {
        // Nenhum ou um app de voz: o "excluir a árvore" nativo resolve sozinho.
        // Sem app de voz, exclui o próprio Telinha (que não toca nada).
        let pid = matched_roots.first().copied().unwrap_or(std::process::id());
        return single(pid, sink);
    }
    let excl: Vec<String> = patterns.to_vec();
    match mixed(non_voice_session_roots(&excl), Some(Box::new(move || non_voice_session_roots(&excl))), sink.clone()) {
        Ok(stop) => Ok(stop),
        Err(e) => {
            // Plano B: exclui só o Discord (ou o primeiro app de voz).
            log::warn!("mistura por sessão falhou ({e}); excluindo só um app de voz");
            let first = procs
                .iter()
                .find(|p| matched_roots.contains(&p.pid) && p.exe.to_lowercase().contains("discord"))
                .map(|p| p.pid)
                .or_else(|| matched_roots.first().copied())
                .unwrap_or(std::process::id());
            single(first, sink)
        }
    }
}
