@echo off
rem 一键构建（Windows）—— 生成单文件绿色软件 host-scanner.exe（双击即用，无任何依赖）
chcp 65001 >nul
cd /d "%~dp0"
echo 正在编译 host-scanner（Win32 原生窗口版，无控制台窗口）...
go build -trimpath -ldflags="-s -w -H windowsgui" -o host-scanner.exe .
if %errorlevel% neq 0 (
    echo 编译失败，请确认已安装 Go (https://go.dev/dl/) 并加入 PATH。
    exit /b 1
)
echo.
echo 编译成功: %~dp0host-scanner.exe
echo 这是绿色单文件软件：双击即可运行，无需安装、无需运行时、无网络服务。
echo 建议右键以「管理员身份运行」以获得 ICMP 探测权限。
