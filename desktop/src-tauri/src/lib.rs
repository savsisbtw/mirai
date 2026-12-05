use std::net::{SocketAddr, TcpStream};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::thread;
use std::time::Duration;
use tauri::path::BaseDirectory;
use tauri::{AppHandle, Manager, RunEvent};

#[cfg(windows)]
mod player_ads;

const SERVER_ADDR: &str = "127.0.0.1:8787";
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

struct ServerProcess {
    child: Mutex<Option<Child>>,
    stop: AtomicBool,
}

fn port_is_busy() -> bool {
    let addr: SocketAddr = SERVER_ADDR.parse().unwrap();
    TcpStream::connect_timeout(&addr, Duration::from_millis(300)).is_ok()
}

fn start_server(app: &AppHandle) -> Option<Child> {
    if port_is_busy() {
        return None;
    }
    let exe = app
        .path()
        .resolve("resources/mirai-server.exe", BaseDirectory::Resource)
        .ok()?;
    if !exe.exists() {
        return None;
    }
    let data_dir = app.path().data_dir().ok()?.join("Mirai");
    std::fs::create_dir_all(&data_dir).ok()?;
    let mut command = Command::new(exe);
    command
        .arg("-addr")
        .arg(SERVER_ADDR)
        .arg("-data")
        .arg(&data_dir)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        command.creation_flags(CREATE_NO_WINDOW);
    }
    command.spawn().ok()
}

fn watch_server(app: AppHandle) {
    loop {
        let state = app.state::<ServerProcess>();
        if state.stop.load(Ordering::Relaxed) {
            break;
        }
        let mut paused = Duration::from_millis(400);
        if let Ok(mut guard) = state.child.lock() {
            if guard.is_none() && !state.stop.load(Ordering::Relaxed) {
                *guard = start_server(&app);
                paused = Duration::from_millis(150);
            }
            if let Some(child) = guard.as_mut() {
                match child.try_wait() {
                    Ok(Some(_)) | Err(_) => {
                        *guard = None;
                        paused = Duration::from_millis(200);
                    }
                    Ok(None) => {}
                }
            }
        }
        if state.stop.load(Ordering::Relaxed) {
            break;
        }
        thread::sleep(paused);
    }
}

fn stop_server(app: &AppHandle) {
    if let Some(state) = app.try_state::<ServerProcess>() {
        state.stop.store(true, Ordering::Relaxed);
        if let Ok(mut guard) = state.child.lock() {
            if let Some(mut child) = guard.take() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
    }
}

pub fn run() {
    let app = tauri::Builder::default()
        .setup(|app| {
            app.manage(ServerProcess {
                child: Mutex::new(None),
                stop: AtomicBool::new(false),
            });
            let handle = app.handle().clone();
            thread::spawn(move || watch_server(handle));
            #[cfg(windows)]
            if let Some(window) = app.get_webview_window("main") {
                window.with_webview(|webview| {
                    if let Err(error) = player_ads::block(webview) {
                        eprintln!("Не удалось настроить фильтр плеера: {error}");
                    }
                })?;
            }
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("не удалось запустить Mirai");

    app.run(|handle, event| {
        if let RunEvent::Exit = event {
            stop_server(handle);
        }
    });
}
