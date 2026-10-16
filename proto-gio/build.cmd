@echo off
rem WinMTR-Go / Gio prototype build script.
rem
rem NOTE: keep this file ASCII-only. cmd.exe parses batch files with the OEM code
rem page (GBK on zh-CN Windows), not UTF-8, so Chinese comments here get mangled and
rem leak "not recognized as an internal or external command" noise into the output.
rem A leading `chcp 65001` does NOT help: the code page is fixed when cmd opens the
rem file. Chinese build notes live in the Go sources / project docs instead.
rem
rem Flags:
rem   -H=windowsgui  GUI subsystem. Without it the exe opens a black console window.
rem   -s -w          drop symbol table and DWARF debug info (no UPX or similar).
rem   -trimpath      strip local absolute paths from the binary, for reproducibility.
rem
rem Icon: the Go linker has no icon switch (see `go tool link`), so the Windows icon
rem must be a PE resource. rsrc.syso is that resource (RT_GROUP_ICON + RT_ICON,
rem generated from icon.ico). go build links every *.syso in the package directory
rem automatically (cmd/go/internal/load/pkg.go, SysoFiles) and cmd/link writes it into
rem the .rsrc section, so no extra flag is needed here. To change the icon:
rem   go run github.com/akavel/rsrc@latest -ico icon.ico -o rsrc.syso
rem A missing rsrc.syso is not an error, it just yields an icon-less exe, so we warn.
cd /d "%~dp0"
go build -trimpath -ldflags "-s -w -H=windowsgui" -o WinMTR-Go.exe .
if errorlevel 1 (
  echo build failed
  exit /b 1
)
if not exist rsrc.syso (
  echo warning: rsrc.syso missing, WinMTR-Go.exe will have no icon
)
echo build ok: %~dp0WinMTR-Go.exe
