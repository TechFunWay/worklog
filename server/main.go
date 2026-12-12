package main

import (
	"flag"
	"fmt"
	"os"

	"smallgo/server/config"
	"smallgo/server/daemon"
	"smallgo/server/server"

	// Blank-import apps so their init() registers routes with the app registry.
	// Add your own apps here.
	_ "smallgo/server/qrcode"
	_ "smallgo/server/worklog"
)

func main() {
	// 子命令必须先看 os.Args[1]：这些模式都不该让 config.Parse() 去解析
	// 后面的参数（setup 自己的选项与 start 的 --open 都不属于服务参数）。
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "setup":
			if err := daemon.RunSetup(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "配置失败：", err)
				os.Exit(1)
			}
			return
		case "start", "stop", "restart", "status":
			configPath := daemon.DefaultConfigPath()
			var err error
			switch os.Args[1] {
			case "start":
				fs := flag.NewFlagSet("start", flag.ContinueOnError)
				open := fs.Bool("open", false, "启动后打开浏览器")
				if parseErr := fs.Parse(os.Args[2:]); parseErr != nil {
					if parseErr == flag.ErrHelp {
						return
					}
					err = parseErr
				} else {
					err = daemon.Start(configPath, *open)
				}
			case "stop":
				err = daemon.Stop(configPath)
			case "restart":
				err = daemon.Restart(configPath)
			case "status":
				err = daemon.Status(configPath)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "操作失败：", err)
				os.Exit(1)
			}
			return
		}
	}
	// Local .env files are a development convenience only: values already
	// supplied by Docker, fnOS or the process environment always take priority.
	config.LoadDotEnv(".env", "server/.env")
	config.Parse()
	server.Start()
}
