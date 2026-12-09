# 程序图标

源图:`assets/docvault-source.png`(Pt 个人符号;深蓝圆角底 + 文档 + 版本箭头)。
`tools/icon` 会裁掉白边、把圆角外做成透明,并生成多尺寸 ICO/PNG。

## 重新生成

```bash
go run ./tools/icon
```

输出:

- `assets/docvault.ico`(16/24/32/48/64/128/256,PNG 压缩)
- `assets/docvault-256.png`(README/发布页)
- `assets/docvault-32.png`(网页标签图标)

## 嵌入 Windows exe

需要先安装 [akavel/rsrc](https://github.com/akavel/rsrc)。本仓库已经提交了生成好的
`.syso`,所以普通构建不需要它;只有改了图标才要重跑:

```bash
go install github.com/akavel/rsrc@latest
rsrc -ico assets/docvault.ico -o cmd/docvault-launch/rsrc_windows_amd64.syso -arch amd64
rsrc -ico assets/docvault.ico -o cmd/docvault/rsrc_windows_amd64.syso -arch amd64
```

启动器的地址对话框和托盘用 exe 里的图标资源(ID 1);没有该资源时退回系统默认图标。
