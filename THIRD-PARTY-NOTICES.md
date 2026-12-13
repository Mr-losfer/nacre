# Third-Party Notices

LS SSH 自身以 MIT 许可发布（见 `LICENSE`）。以下组件随本项目一同分发，各自保留原许可。

## 前端

### xterm.js 5.3.0

- 文件：`web/static/vendor/xterm.js`、`web/static/vendor/xterm.css`
- 项目：https://github.com/xtermjs/xterm.js
- 许可：MIT

```
Copyright (c) 2014-2023, The xterm.js authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

### xterm-addon-fit 0.8.0

- 文件：`web/static/vendor/fit.js`
- 项目：https://github.com/xtermjs/xterm.js/tree/master/addons/xterm-addon-fit
- 许可：MIT（版权归 The xterm.js authors，条款同上）

### xterm-addon-webgl 0.18.0

- 文件：`web/static/vendor/xterm-webgl.js`
- 项目：https://github.com/xtermjs/xterm.js/tree/master/addons/addon-webgl
- 许可：MIT（版权归 The xterm.js authors，条款同上）

### CodeMirror 5.65.16

- 文件：`web/static/vendor/codemirror.*`、`web/static/vendor/cm-*.js`
- 项目：https://github.com/codemirror/codemirror5
- 许可：MIT

```
Copyright (C) by Marijn Haverbeke <marijnh@gmail.com> and others

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```

## 后端（Go 依赖）

以下模块在编译期链接进二进制，均采用宽松许可。

| 模块 | 版本 | 许可 |
|---|---|---|
| golang.org/x/crypto | v0.31.0 | BSD-3-Clause |
| golang.org/x/sys | v0.28.0 | BSD-3-Clause |
| github.com/pkg/sftp | v1.13.6 | BSD-2-Clause |
| github.com/gorilla/websocket | v1.5.3 | BSD-2-Clause |
| github.com/kr/fs | v0.1.0 | BSD-3-Clause |

完整依赖树可用 `go mod graph` 查看；各模块的 LICENSE 文件随模块缓存分发。

## 字体

界面只使用系统字体栈（`-apple-system`、`Segoe UI`、`PingFang SC`、`Noto Sans CJK` 等），不打包任何字体文件。终端字体同理，回退到系统等宽字体。
