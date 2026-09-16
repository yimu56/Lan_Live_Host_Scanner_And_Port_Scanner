# 主机扫描器 · Host Scanner

> 纯 Go 标准库手写的 Windows 原生 GUI 存活主机扫描器 —— **零第三方依赖、绿色单文件、双击即用**。

[![Platform](https://img.shields.io/badge/platform-Windows%2010%2F11-0078D6?logo=windows&logoColor=white)](#)
[![Go](https://img.shields.io/badge/Go-1.21%2B-00ADD8?logo=go&logoColor=white)](#)
[![Dependencies](https://img.shields.io/badge/dependencies-0-brightgreen)](#)
[![License](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)

---

## 这是什么

一个用 Go 写的桌面端内网存活主机扫描工具。它不依赖 Fyne / Walk / `golang.org/x/sys` 等任何
第三方包，而是通过标准库 `syscall` 直接加载 `user32.dll` / `gdi32.dll` / `comctl32.dll`，
**手写 Win32 窗口类、消息循环和 `WM_PAINT` 自绘**，做出来的是真正的原生窗口，而不是网页壳
或控制台程序。

编译产物只有一个 `host-scanner.exe`，绿色免安装。

## 亮点

- **零第三方依赖** —— 只用 Go 标准库，`go build` 时无需联网拉取任何模块。`go.mod` 里没有
  `require` 块。
- **真·原生窗口** —— 不用 WebView、不起 HTTP 服务，直接 `CreateWindowEx` + 消息循环。
- **绿色单文件** —— 编译后约 2.4 MB 一个 exe，双击运行，不写注册表、不带安装程序。
- **深度定制的可视化** —— 深色主题 + 16×16 自绘网格，一眼看清 /24 网段里谁在线、谁开了端口。
- **扫描引擎干净** —— Goroutine 工作池 + `context` 取消，点「停止」可优雅中断，不留僵尸协程。

## 功能

### 1. 存活扫描（双探针 OR 判定）

| 探针 | 说明 |
| --- | --- |
| **A. ICMP Echo** | 手工构造 ICMP 报文（含校验和计算）走原始套接字，需管理员权限；不可用时自动降级 |
| **B. TCP Connect** | 并发连接指定端口列表，任意端口通即判定存活 |

判定逻辑是 **两个探针做 OR**：任一命中就算存活，并记录最短 RTT 与所有开放端口。

可配置项：

- 目标网段（CIDR，默认 `192.168.1.0/24`，可省略 `/24` 自动补齐）
- 快速探测端口列表（默认 `22,80,443,3389,8080`，最多 20 个，支持中英文逗号/空格/分号分隔）
- 单次超时（默认 1000 ms）
- 并发协程数（默认 100）
- 单次扫描地址数上限 `2^20`，超出会提示改用更小的前缀

### 2. 网格可视化

16×16 网格一一映射 `x.x.x.1` ~ `x.x.x.254`，每个格子自绘：

| 外观 | 含义 |
| --- | --- |
| 深灰底 | 未扫描 |
| 灰块 | 离线 |
| 绿色块 | 存活 |
| 亮绿块 + 四角标记 | 存活 **且** 有开放端口 |
| 蓝色边框 | 当前选中 |
| 高亮描边 | 鼠标悬停 |

格子中间会直接标出 IP 末位，扫描过程中实时刷新。

### 3. 存活主机列表

右侧 `ListView` 三列展示 **IP 地址 / 延迟(ms) / 开放端口**，按 IP 排序，扫描结束后统一刷新。

### 4. 右键菜单

在网格格子或列表行上右键：

- **Ping 测试…** —— 自定义目标、间隔、超时、次数、探测方式（自动 / ICMP / TCP）与 TCP 端口；
  实时输出每次结果，结束时给出丢包率与延迟统计
- **端口扫描…** —— 自定义起始/结束端口、超时、并发，带进度条；结果自动标注常见服务名
  （内置约 80 条端口→服务映射，如 `443→HTTPS`、`6379→Redis`、`27017→MongoDB`）
- **复制 IP 地址** —— 写入系统剪贴板

### 5. 实时进度

顶部进度条 + 状态栏显示 `已扫描 / 总数 / 存活数`。为避免消息洪水卡死 UI，进度消息做了节流
（每完成 8 个地址才投递一次）。

## 快速开始

### 前置要求

- Windows 10 / 11（仅支持 Windows，Win32 原生实现）
- [Go 1.21+](https://go.dev/dl/)（仅编译时需要，运行时不需要任何环境）

### 构建

双击 `build.bat`，或手动执行：

```bash
go build -trimpath -ldflags="-s -w -H windowsgui" -o host-scanner.exe .
```

> `-H windowsgui` 让程序不附带控制台黑框（纯 GUI 程序）；
> `-s -w` 去掉符号表与调试信息，减小体积；
> `-trimpath` 抹掉构建机上的绝对路径。

### 运行

直接双击 `host-scanner.exe`。

> **建议右键 → 以管理员身份运行**，这样才能使用 ICMP 探测。非管理员模式下程序会自动降级为
> 纯 TCP 探测，功能不受影响，只是对「不开任何常见端口但能 ping 通」的主机会漏判。

## 使用示例

```
1. 目标网段填 192.168.1.0/24，端口保持 22,80,443,3389,8080，点「开始扫描」
2. 观察网格：绿色/亮绿色格子就是存活主机
3. 在某个亮绿色格子上右键 →「端口扫描…」，起止填 1 / 1024，开始
4. 在右侧列表右键 →「复制 IP 地址」，粘贴到别处使用
```

## 项目结构

```
host-scanner-win/
├── main.go        # 主窗口、布局、消息循环、扫描调度、右键菜单、剪贴板
├── network.go     # 网络探测核心：CIDR 展开 / ICMP / TCP / 双探针 / Ping / 端口扫描
├── grid.go        # 16×16 网格自绘控件（自定义窗口类 + WM_PAINT）
├── dialogs.go     # Ping 对话框、端口扫描对话框
├── controls.go    # 控件创建封装（按钮/编辑框/列表/进度条/组合框）+ 配色表
├── winapi.go      # Win32 API 声明与常量（syscall.NewLazyDLL）
├── build.bat      # 一键构建脚本
├── LICENSE        # MIT
└── README.md
```

代码约 2600 行，纯标准库，无外部依赖。

## 技术实现要点

**为什么必须 `runtime.LockOSThread()`**
Windows 消息队列绑定在具体 OS 线程上。Go runtime 可能把 goroutine 调度到不同线程，
不锁定就会导致 `GetMessageW` 收不到消息、窗口假死。`main` 第一行就锁死主线程。

**动态加载系统 DLL，不写 CGO**

```go
user32   = syscall.NewLazyDLL("user32.dll")
gdi32    = syscall.NewLazyDLL("gdi32.dll")
comctl32 = syscall.NewLazyDLL("comctl32.dll")
```

好处是编译无需 C 编译器（无 gcc 也能出包），代价是所有结构体（`WNDCLASSEXW`、`MSG`、
`PAINTSTRUCT`、`RECT`、`POINT`…）和常量都得手工声明，指针转换全靠 `unsafe`。

**ICMP 探测不用外部命令**
没有去 `exec ping.exe`，而是自己拼 ICMP Echo 报文、算反码校验和、校验
Echo Reply 的 id/seq，这样才拿得到精确 RTT，也不依赖系统语言和 `ping` 的行为差异。
IPv4 报文会按 IHL 跳过 IP 头再解析 ICMP。

**UI 线程与扫描协程的通信**
扫描跑在独立 goroutine 里，结果不直接碰控件，而是 `PostMessage` 把自定义消息
（如 `WM_SCAN_PROGRESS`）投回 UI 线程处理 —— Win32 控件不是线程安全的，
跨线程只能通过消息。网格数据用 `sync.Mutex` 保护，计数用原子操作。

**节流防卡死**
`/24` 网段 254 个地址，如果每个都发消息会淹没消息队列。实现里每完成 8 个才投递一次进度，
存活主机也用「仅重绘 + 结束时统一重建列表」而不是逐个插入。

## 常见问题

<details>
<summary><b>提示「ICMP 探测不可用」怎么办？</b></summary>

用管理员身份重新运行即可。原始套接字（`ip4:icmp`）在 Windows 上需要管理员权限。
不授权也能用，程序会自动降级为 TCP 探测，只是可能漏掉「能 ping 通但没开常见端口」的主机。
</details>

<details>
<summary><b>编译报错找不到 go 命令？</b></summary>

安装 Go 后需把 `%GOROOT%\bin` 加入 `PATH`，然后重开命令行窗口。
本项目无第三方依赖，**不需要联网**、不需要 `go mod download`。
</details>

<details>
<summary><b>能扫公网 / 大网段吗？</b></summary>

技术上可以，但单次扫描地址数上限是 `2^20`（约 104 万），超过会直接报错让你换更小的前缀。
`/16` 是 65534 个地址，配合并发 100 大概要跑几分钟。

请只扫描**你自己拥有或已获授权**的网络，见下方免责声明。
</details>

<details>
<summary><b>为什么编译出来有 2.4 MB，能更小吗？</b></summary>

`build.bat` 里已经带了 `-s -w`。继续压需要 `upx` 之类的壳，但会触发杀软误报，
不建议对网络工具这么做。
</details>

## 免责声明

本项目仅供**网络运维、资产盘点、教学研究**等合法用途，用于探测你**自己拥有或已获得明确
书面授权**的网络。

未经授权对他人网络进行扫描、探测可能违反《中华人民共和国网络安全法》等相关法律法规。
使用者应自行承担因使用本工具产生的一切法律责任，作者不对任何滥用行为负责。

## 许可证

[MIT](./LICENSE) © 2026 yimu56
