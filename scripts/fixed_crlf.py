#!/usr/bin/env python3
"""把发行目录里的 .bat 统一成 CRLF 行尾。

为什么单独一个脚本：bat 文件用 LF 时，Windows 的 cmd 会把 rem 注释和下一行
粘在一起执行，导致「启动.bat 一跑就报错」。仓库里存的已是 CRLF，这里在打包
时再兜一次，防止有人用编辑器改成 LF 后重新打包。
"""
import os
import sys

target = sys.argv[1] if len(sys.argv) > 1 else "."
for name in ["启动.bat", "setup.bat", "停止.bat"]:
    path = os.path.join(target, name)
    if not os.path.isfile(path):
        print(f"跳过（不存在）: {path}")
        continue
    data = open(path, "rb").read()
    fixed = data.replace(b"\r\n", b"\n").replace(b"\n", b"\r\n")
    if fixed != data:
        open(path, "wb").write(fixed)
    print(f"CRLF 就绪: {name}（{len(fixed)} 字节）")
