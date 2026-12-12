@echo off
setlocal
cd /d "%~dp0"

rem 首次运行进入交互式 setup；以后按本机已保存的配置后台启动并打开浏览器
if exist "worklog.config.json" (
  worklog.exe start --open
) else (
  worklog.exe setup
)

if errorlevel 1 (
  echo.
  echo 启动失败，请查看上面的错误提示，或双击 setup.bat 重新配置。
  pause
)
