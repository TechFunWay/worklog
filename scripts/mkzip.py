#!/usr/bin/env python3
"""把发行目录打成 zip，中文文件名不乱码。

为什么不用 Info-ZIP 的 zip 命令：它对非 ASCII 文件名不带 UTF-8 标志位
（general purpose bit 11），Windows 资源管理器解压出来会变成乱码。
Python 的 zipfile 在文件名含非 ASCII 字符时会自动置这个标志，因此 Windows
打包统一走本脚本（2026-12-02 Windows 用户实测反馈）。

用法: mkzip.py <构建目录> <包目录名>
生成 <构建目录>/<包目录名>.zip，并把 <构建目录>/<包目录名>/ 的内容放在包根。
"""
import os
import sys
import zipfile


def main() -> int:
    if len(sys.argv) != 3:
        print(__doc__)
        return 2
    build, name = sys.argv[1], sys.argv[2]
    root = os.path.join(build, name)
    if not os.path.isdir(root):
        print(f"目录不存在: {root}")
        return 1
    zip_path = os.path.join(build, name + ".zip")
    if os.path.exists(zip_path):
        os.remove(zip_path)
    count = 0
    with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as zf:
        for dirpath, dirnames, filenames in os.walk(root):
            dirnames.sort()
            rel_dir = os.path.relpath(dirpath, build).replace(os.sep, "/")
            zf.write(dirpath, rel_dir + "/")
            for fname in sorted(filenames):
                # 跳过 macOS 的 AppleDouble 垃圾文件
                if fname.startswith("._") or fname == ".DS_Store":
                    continue
                zf.write(os.path.join(dirpath, fname), rel_dir + "/" + fname)
                count += 1
    print(f"打包完成: {zip_path}（{count} 个文件，{os.path.getsize(zip_path)} 字节）")
    return 0


if __name__ == "__main__":
    sys.exit(main())