//! 把图标、清单和版本信息编进 exe。
use std::process::Command;

fn main() {
    println!("cargo:rerun-if-changed=../internal/desktop/icon.ico");
    println!("cargo:rerun-if-changed=build.rs");
    if std::env::var("CARGO_CFG_WINDOWS").is_err() {
        return;
    }
    let out = std::path::PathBuf::from(std::env::var("OUT_DIR").unwrap());
    let v = std::env::var("CARGO_PKG_VERSION").unwrap();
    let n = format!("{},0", v.replace('.', ","));
    let ico = std::fs::canonicalize("../internal/desktop/icon.ico").unwrap();
    let ico = ico.to_string_lossy().trim_start_matches(r"\\?\").replace('\\', "/");
    std::fs::write(
        out.join("app.manifest"),
        r#"<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<assemblyIdentity type="win32" name="AtlanYuey.AYAnime" version="1.0.0.0"/>
<dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
<trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo>
<compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility>
<application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
<dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
<longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
<activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
</windowsSettings></application>
</assembly>"#,
    )
    .unwrap();
    let rc = format!(
        r#"#pragma code_page(65001)
1 ICON "{ico}"
1 24 "app.manifest"
1 VERSIONINFO
FILEVERSION {n}
PRODUCTVERSION {n}
FILEOS 0x40004
FILETYPE 1
BEGIN
BLOCK "StringFileInfo" BEGIN BLOCK "080404b0" BEGIN
VALUE "FileDescription", "AY-Anime"
VALUE "ProductName", "AY-Anime"
VALUE "FileVersion", "{v}"
VALUE "ProductVersion", "{v}"
VALUE "OriginalFilename", "AY-Anime.exe"
END END
BLOCK "VarFileInfo" BEGIN VALUE "Translation", 0x804, 1200 END
END
"#
    );
    std::fs::write(out.join("app.rc"), rc).unwrap();
    let tool = std::env::var("WINDRES").unwrap_or_else(|_| if cfg!(windows) { "windres".into() } else { "x86_64-w64-mingw32-windres".into() });
    let ok = Command::new(tool).current_dir(&out).args(["-i", "app.rc", "-O", "coff", "-o", "app.o"]).status().is_ok_and(|s| s.success());
    assert!(ok, "资源编译失败，需要 windres");
    println!("cargo:rustc-link-arg-bins={}", out.join("app.o").display());
}
