use tauri::webview::PlatformWebview;
use webview2_com::Microsoft::Web::WebView2::Win32::{
    ICoreWebView2_22, COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL,
    COREWEBVIEW2_WEB_RESOURCE_REQUEST_SOURCE_KINDS_ALL,
};
use webview2_com::WebResourceRequestedEventHandler;
use windows_core::{w, Interface, PCWSTR};

const AD_HOSTS: &[&str] = &[
    "doubleclick.net",
    "googlesyndication.com",
    "googleadservices.com",
    "google-analytics.com",
    "imasdk.googleapis.com",
    "adfox.ru",
    "an.yandex.ru",
    "adservice.yandex.ru",
    "alloviewroll.com",
];

const AD_RESOURCES: &[&str] = &["*/rmp-vast*.js*", "*/adsbygoogle.js*", "*/ima3.js*"];

pub fn block(webview: PlatformWebview) -> windows_core::Result<()> {
    unsafe {
        let view = webview.controller().CoreWebView2()?;
        let modern = view.cast::<ICoreWebView2_22>().ok();
        let env = webview.environment();
        let handler = WebResourceRequestedEventHandler::create(Box::new(move |_, args| {
            if let Some(args) = args {
                let response = env.CreateWebResourceResponse(
                    None,
                    204,
                    w!("No Content"),
                    w!("Cache-Control: no-store"),
                )?;
                args.SetResponse(&response)?;
            }
            Ok(())
        }));
        view.add_WebResourceRequested(&handler, &mut 0)?;

        let host_filters = AD_HOSTS
            .iter()
            .flat_map(|host| [format!("*://{host}/*"), format!("*://*.{host}/*")]);
        for rule in host_filters.chain(AD_RESOURCES.iter().map(|rule| (*rule).to_owned())) {
            let wide: Vec<u16> = rule.encode_utf16().chain([0]).collect();
            let pattern = PCWSTR(wide.as_ptr());
            if let Some(modern) = &modern {
                modern.AddWebResourceRequestedFilterWithRequestSourceKinds(
                    pattern,
                    COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL,
                    COREWEBVIEW2_WEB_RESOURCE_REQUEST_SOURCE_KINDS_ALL,
                )?;
            } else {
                view.AddWebResourceRequestedFilter(pattern, COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)?;
            }
        }
    }
    Ok(())
}
