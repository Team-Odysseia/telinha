use std::path::Path;

fn main() {
    // O endereço do backend vem de apps/desktop/.env (VITE_API_URL) ou da
    // variável TELINHA_API_URL, e fica embutido no binário.
    println!("cargo:rerun-if-changed=../.env");
    println!("cargo:rerun-if-env-changed=TELINHA_API_URL");
    let mut api = std::env::var("TELINHA_API_URL").ok();
    if api.is_none() {
        if let Ok(env) = std::fs::read_to_string(Path::new("../.env")) {
            for line in env.lines() {
                if let Some(v) = line.strip_prefix("VITE_API_URL=") {
                    api = Some(v.trim().to_string());
                }
            }
        }
    }
    println!(
        "cargo:rustc-env=TELINHA_API_URL={}",
        api.unwrap_or_else(|| "http://localhost:8080".into())
    );
    // Captura de áudio do macOS (process taps do Core Audio).
    if std::env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("macos") {
        println!("cargo:rerun-if-changed=src/audio/macos.m");
        cc::Build::new().file("src/audio/macos.m").flag("-fobjc-arc").flag("-Wno-unused-parameter").compile("telinha_audio");
        for fw in ["Foundation", "AppKit", "CoreAudio", "CoreGraphics"] {
            println!("cargo:rustc-link-lib=framework={fw}");
        }
    }
    tauri_build::build()
}
