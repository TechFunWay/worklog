# 工记 WorkLog

记工记账应用，面向班组 / 包工头 / 个体用工：**按天、按时、计件记工，工资自动计算**，
借支与结算管理，一键月结并生成工资条，支持数据导出备份。

在飞牛 fnOS 上可通过 NAS 账号一键登录；也支持 Docker 与裸二进制部署。

**📖 怎么用**：见 [使用指南](docs/05-使用指南.md) —— 三分钟上手、扫码报工全流程（建码 / 报工地址 / 打印分发）、
报工审核与批量报工、考勤对工与导出到 NAS、结算与工资条、备份恢复，以及常见问题排查。

## 界面预览

> 以下截图取自 v0.8.0 实拍，数据为演示用示例数据（不含任何真实姓名与内网地址）。

**工作台**：本月应付、待结算与借支提醒一目了然

![工作台](images/screenshots/worklog-dashboard.png)

**记工**：点工 / 点时 / 折天 / 工时统计 / 计件 / 休息六种录入，计件项目自动带出默认单价；工时统计可把正常与加班工时分别折算成天

![记工](images/screenshots/worklog-record.png)

**扫码报工**：工人不用注册账号，扫工位二维码只填数量，产品名自动带出；提交后由班组长审核

<p>
  <img src="images/screenshots/worklog-entry.png" width="300" alt="工人扫码报工" />
  <img src="images/screenshots/worklog-entry-codes.png" width="640" alt="报工码管理" />
</p>

**报工审核 / 批量报工**：待审记录逐条或批量确认，也可按产品给整班工人集中代录

<p>
  <img src="images/screenshots/worklog-review.png" width="640" alt="报工审核" />
  <img src="images/screenshots/worklog-batch.png" width="640" alt="批量报工" />
</p>

**工人与借支**：一个工人一条档案（日薪 / 时薪 / 月薪，可绑应用账号）；借支按现金 / 微信 / 支付宝记账，结算自动抵扣

<p>
  <img src="images/screenshots/worklog-workers.png" width="640" alt="工人档案" />
  <img src="images/screenshots/worklog-advance.png" width="640" alt="借支管理" />
</p>

**工地与单价**：工地可设默认日工 / 小时单价，同一工人可按工地单独定价，记工自动带出（优先级 手动 > 工地工人价 > 工地默认价 > 工人档案）

![工地单价](images/screenshots/worklog-project-prices.png)

**考勤表**：整月出勤日历与当月工钱汇总，任意日期可点进记工，正常天与加班天分开显示，支持导出考勤表

![考勤表](images/screenshots/worklog-attendance.png)

**拍照考勤**：班组长拍一张集体照，人脸检测与比对全部在手机浏览器本地完成，照片与人脸特征不上传服务器；一次确认只记出勤，不自动生成工资

<p>
  <img src="images/screenshots/worklog-photo.png" width="640" alt="拍照考勤" />
  <img src="images/screenshots/worklog-mobile-photo.png" width="270" alt="手机端拍照考勤" />
</p>

**考勤申诉**：工人对漏记、错记、场次错误提交申诉，班组长或老板审核处理并留痕；审核不会自动改动工资

![考勤申诉](images/screenshots/worklog-appeals.png)

**规则中心**：班次折算、拍照场次、识别阈值集中管理，支持全局 / 班组 / 工地 / 工人四级作用域与优先级，历史记录保存规则快照

![规则中心](images/screenshots/worklog-rules.png)

**我的班组**：可建多个班组并随时切换，给每个成员设日薪/时薪

![我的班组](images/screenshots/worklog-team.png)

**结算与工资条**：未结算汇总按人核对应发、借支与净应付；工资条写明工号、出勤期间、正常与加班折算、付款流水与调整项

<p>
  <img src="images/screenshots/worklog-settlement.png" width="640" alt="结算" />
  <img src="images/screenshots/worklog-payroll.png" width="640" alt="工资条" />
</p>

**统计**：月度统计与自定义时间段查询

![统计](images/screenshots/worklog-stats.png)

**深色主题**：工地夜间也能看清记工明细

![深色主题](images/screenshots/worklog-dashboard-dark.png)

**手机端**（375 × 667，控件整体紧凑）：工作台、记工、报工审核（底栏带待审角标）、考勤、拍照考勤、规则、班组与导出

<p>
  <img src="images/screenshots/worklog-mobile-dashboard.png" width="270" alt="手机端工作台" />
  <img src="images/screenshots/worklog-mobile-record.png" width="270" alt="手机端记工" />
  <img src="images/screenshots/worklog-mobile-review.png" width="270" alt="手机端报工审核" />
  <img src="images/screenshots/worklog-mobile-attendance.png" width="270" alt="手机端考勤" />
  <img src="images/screenshots/worklog-mobile-photo.png" width="270" alt="手机端拍照考勤" />
  <img src="images/screenshots/worklog-mobile-rules.png" width="270" alt="手机端规则中心" />
  <img src="images/screenshots/worklog-mobile-team.png" width="270" alt="手机端班组" />
  <img src="images/screenshots/worklog-mobile-export.png" width="270" alt="手机端导出" />
</p>

**数据备份与恢复**：导出 CSV / JSON 与数据库快照，支持从本地上传备份文件恢复（换机迁移），恢复前自动做安全快照

![数据备份](images/screenshots/worklog-backup.png)

其余截图见 [images/screenshots/](images/screenshots/)，同一套图也随发行目录分发（`release/<版本>/screenshots-<版本>.zip`）。

## 功能

### 记工（核心）
- 三种计薪方式：点工（按天，支持半天）/ 点时（按小时）/ 计件（数量 × 单价）
- **工时统计**：正常工时与加班工时分别填写，各自按“N 小时 = 1 天”折算；不足一个计工单位可配置为按 1 天、不计或四舍五入，加班与正常同价，旧「折天」完整保留；考勤月历、网格、Excel 和图片展示正常天/加班天拆项
- **规则中心**：班次折算、拍照考勤场次与识别阈值统一按规则管理，支持全局/班组/工地/工人作用域、优先级、生效时间、版本快照与变更审计；旧班次规则自动同步，历史记录不随规则修改而重算
- 单价自动带出：工人默认日薪 / 时薪、计件项目默认单价，单条可覆盖
- 工资实时计算，服务端以整数「分」存储，避免浮点误差
- 日历式记工页，移动端优先，30 秒完成一笔录入
- 工地 / 项目维度（选填），统计可按工地筛选
- **工地上下文切换**：记工页可按工地筛选当日记录与合计，新记工默认落到当前工地；工地选项默认上次
- **一键记工**：按当前（或上次）工地 + 点工 1 天 + 工人默认单价直接记一笔，不弹窗；月薪工自动折算
- 休息标记、多天连记、确认并再记一笔

### 扫码报工与审核（工厂计件场景）
- **报工码**：老板/组长为产品（计件项目）生成二维码，工人用手机扫码，**免登录**、不装应用、不用飞牛账号
- 报工码可只绑产品、只绑工人，或**产品 + 工人双绑定**：双绑定后扫码只剩「数量」一个输入框，产品名自动带出
- 支持打印海报或「每人一张专属码」；专属码会把工人和产品预设好，贴在工位/发到群里即可
- 提交默认进入**待审核**，班组长在「报工审核」里逐条或批量通过/驳回；只有审核通过的记录才计入考勤、统计、结算与工资条
- 员工在应用内自己记工也可按班组开关决定是否先待审（班组设置里可开关）
- **批量报工**：班组长选产品与日期，给一班工人集中填数量，一次提交直接生效，适合收工后统一代录
- 公网 / 内网均可：同一套页面，用工人手机能打开的地址（内网 IP:端口或公网直连）生成二维码即可；飞牛网关地址需要 NAS 登录，页面内会提示改用直连地址
- 报工接口按出口 IP 单独放宽限流（默认 300+ 次/分钟），几十台手机共用一个车间 Wi-Fi 也能正常交班报工

### 考勤与对工
- **拍照考勤**：班组长用手机浏览器拍集体照，人脸检测与匹配在本机完成，照片和模板不上传；一次确认只记出勤，不自动生成工资，支持人工复核、手动勾选与撤回；可纯手动考勤，不启用人脸
- **考勤申诉**：工人可提交漏记、错记、场次错误申诉，老板或班组长审核后人工修正，不自动改工资
- 考勤表：月历展示每个工人的出勤（1个工 / 0.5个工 / 小时 / 件 / 休），月度汇总工钱；任意日期可点进记工
- **按工地看考勤**：考勤表可切换工地（含「未分工地」），日历与汇总只显示该工地
- **自定义时间段查询**：按起止日期（快捷：本月 / 上月 / 近7天 / 近30天）查看每位工人的考勤天数、点工折合、计时、计件、休息与工钱
- **一键对工**：为某个工人某段时间生成对工单（明细 + 合计），可复制中文文本发微信给工人核对，或下载 CSV 存档
- **导出 Excel 到 NAS**：按整月或自定义时间段生成 Excel，含「考勤表 / 工资条 / 逐日明细」三张工作表；保存到服务器导出目录（默认 `<数据目录>/exports`），适合直接指向 NAS 共享文件夹归档
- **导出考勤表图片到 NAS**：月度考勤表一键渲染成 PNG 存到同一目录（`pictures/` 子目录），可直接发微信或相册
- **最近导出**：弹窗内查看、下载、删除最近 100 个导出文件（老板 / 班组长）
- 管理员可在「系统管理 → 系统配置 → 导出目录」把保存位置改成 NAS 共享文件夹（绝对路径）；本机 CSV / Excel 仍由浏览器保存到「下载」文件夹

### 角色与班组（v0.2 起，v0.3 增强）
- 老板 / 组长 / 员工三种角色：老板建班组，凭邀请码加入；管理员也可在用户管理里把已有账号直接加入班组
- **可创建多个班组**并随时切换，每个班组独立维护邀请码、成员与备注
- **成员单价**：给每个成员设日薪/时薪，记工时自动带出
- 组长可帮工人记工、记借支；**员工只能给自己记工**，可查看自己的考勤、工资、结算单

### 结算与工资条
- 未结算汇总：按工人实时汇总应发、借支、净应付
- 单人结算 / 一键月结，结算后记录锁定，可撤销重结
- 未结工资可按人结算，也可按项目（工地）结算
- 工资条：明细 + 借支抵扣 + 实发 + 签字栏，一键导出 PNG 图片（微信直接发给工人）或复制文字
- 已结账记录：按工人 / 时间段查询，导出 CSV

### 借支
- 记录工人预支（现金 / 微信 / 支付宝），结算时自动抵扣

### 统计
- 月度统计：每人工人出勤天数、工时、计件数量、应发工资、借支、净额
- 按人员 + 时间段自定义查询，明细与汇总，CSV 导出

### 数据安全
- 所有数据本地 SQLite（WAL 模式），不联网、不上报
- 数据按用户隔离，多用户互不可见
- CSV / JSON 导出，管理员可下载数据库快照备份

### 账号与安全
- 用户名密码注册登录，第一个注册用户自动成为超级管理员
- 飞牛 fnOS NAS 账号一键登录（自动绑定 / 注册）
- 超级管理员（第一次注册的账号）：可在「用户管理」里添加管理员、把普通用户设为管理员；超级管理员账号受保护，不能降级、禁用、删除，也不能由后台重置密码
- 管理员：用户管理、系统配置、审计日志（普通管理员只能管理普通用户，不能添加或管理系统设置管理员）

## 安装与使用（零基础照着做）

### 0. 先搞懂一件事：它是网页服务

**这个程序没有桌面窗口，也不是双击就弹界面的软件。** 它启动后会在你的电脑上开一个「网站」，你用**浏览器**访问就能用。

- 启动时弹出的**黑色命令行窗口就是服务本身**，用的时候别关它——关掉窗口，网站就停了。
- 双击 `worklog.exe` 之所以「没反应」，是因为它是**后台服务**，不带界面；请用下面 Windows 一节的 `启动.bat`，或手动在命令行里启动。
- 第一次打开要**注册**，第一个注册的账号自动成为**超级管理员**（老板）；工人可以用扫码报工（免登录），也可以被邀请进班组。

> ⚠️ **前端目录要知道**：程序会按 `./` → `./www` → `./ui` → `./static/dist` 自动寻找网页；本机压缩包通常能直接找到 `static\dist`。
> 如果终端出现「前端目录不可用」告警，请显式带上 `-web-dir ./static/dist`（Windows 写 `-web-dir .\static\dist`），否则浏览器可能显示 404 白页。
> 路径含中文或空格时要用引号包起来，例如 `-web-dir "D:\工记\static\dist"`。下面每一处命令都替你带好了，照抄即可。

### 1. 选一种安装方式

| 你的情况 | 用哪个方式 | 一句话理由 |
|---|---|---|
| 有一台飞牛 NAS | [飞牛 fnOS](#6-方式五飞牛-fnos应用中心安装包) | 点几下装好，开机自启，手机随时访问 |
| 有 Docker（群晖/威联通/服务器/自己电脑） | [Docker](#5-方式四docker推荐-nas--服务器) | 一条命令，升级方便，数据不丢 |
| Windows 电脑，不想装任何东西 | [Windows](#2-方式一windows) | 解压即用 |
| Mac 电脑 | [macOS](#3-方式二macos) | 解压即用 |
| Linux 服务器 | [Linux](#4-方式三linux) | 解压即用，可配开机自启 |

下载渠道（五种方式都用这里的包）：

| 渠道 | 地址 |
|---|---|
| GitHub Releases（推荐） | <https://github.com/TechFunWay/worklog/releases> —— 各平台压缩包、飞牛 `.fpk`、`docker-compose.yml` |
| Gitee 仓库 | <https://gitee.com/TechFunWay/worklog> —— 源码与标签镜像，安装包请用 GitHub Releases |
| Docker 镜像 | `docker pull techfunways/worklog:latest`（amd64 / arm64 多平台） |
| 官网介绍页 | <https://techfunway.wycto.cn/fnapp/worklog> |

**文件名怎么读**：`techfunway-worklog-v0.7.0-windows-amd64.zip`

- `windows` / `macos` / `linux` = 系统（`macos` 就是 macOS）
- `amd64` = Intel/AMD 的 64 位（绝大多数电脑）；`arm64` = ARM 64 位（Apple 芯片 M1/M2/M3/M4、部分 NAS）
- `.zip` 是 Windows 包，`.tar.gz` 是 macOS / Linux 包，`.fpk` 是飞牛安装包
- 文件名里的 `v0.7.0` 只是举例，**以 Releases 页面最新版本号为准**

### 2. 方式一：Windows

1. **下载** `techfunway-worklog-v<版本>-windows-amd64.zip`。
2. **解压**：右键压缩包 → 解压到当前文件夹。**不要在压缩包里直接双击运行**，必须先解压。解压后目录里应该有这两样，**`worklog.exe` 和 `static` 文件夹一个都不能少、不能分开**：

   ```
   techfunway-worklog-v<版本>-windows-amd64\
   ├── 启动.bat          ← 双击它（首次进向导，以后直接后台启动并开浏览器）
   ├── setup.bat         ← 重新配置
   ├── 停止.bat          ← 停止后台服务
   ├── 使用说明.txt      ← 纯文本说明书
   ├── worklog.exe       ← 后端服务（含接口，也含 setup/start/stop/restart/status）
   └── static\
       └── dist\        ← 前端网页，缺了浏览器只会显示 404
   ```

3. **双击包里的 `启动.bat`（推荐，v0.8.0 起包里已自带，不用自己写脚本）**。

   - **第一次双击**会进入中文向导，依次问你：监听地址、端口、数据目录、前端目录、上传目录、日志模式、要不要后台启动、要不要现在打开浏览器 —— **每一步直接回车就用默认值**（默认端口 8909、数据存 `data\`、网页读 `static\dist`）。答完自动保存成 `worklog.config.json` 并在后台启动，浏览器也会自动打开。
   - **以后再双击**就直接按上次配置后台启动并打开浏览器，**关掉那个黑色窗口服务也照样在跑**。
   - 想改配置：双击 `setup.bat` 重新走一遍向导。
   - 想停服务：双击 `停止.bat`。

   包里另有 `使用说明.txt`，把上面几步和常见问题写成了一份纯文本，手边没网页时照着做即可。

4. **或者手动启动**：在解压目录的地址栏输入 `cmd` 回车（在该目录打开命令行），然后输入：

   ```bat
   worklog.exe -data-dir .\data -web-dir .\static\dist
   ```

   > Windows 里要写 `worklog.exe`，**不要写 `./worklog.exe`**（`./` 是 macOS / Linux 的写法，Windows 会提示「不是内部或外部命令」）。
5. **成功的样子**：向导跑完后窗口打印「工记已后台启动」并给出访问地址与日志位置；浏览器自动打开 <http://localhost:8909> 就是好了。任何时候想看状态，双击 `启动.bat` 或执行 `worklog.exe status`：

   ```bat
   worklog.exe status
   ```

   ```
   工记：运行中
   访问地址：http://127.0.0.1:8909
   监听地址：0.0.0.0:8909
   数据目录：C:\...\data
   日志文件：C:\...\data\logs\service.log
   PID：12345
   ```

6. **打开使用**：浏览器地址栏输入 <http://localhost:8909>，先点「注册」建管理员账号。
7. **关闭服务**：双击 `停止.bat`（或执行 `worklog.exe stop`）。用第 4 步那种前台方式启动的，按 `Ctrl + C` 即可。
8. **让手机也能访问**：见[常见问题](#10-常见问题)里的「手机怎么访问」。

### 3. 方式二：macOS

1. **先看芯片**：苹果菜单 → 关于本机 → 「芯片」一栏。`Apple M1 / M2 / M3 / M4` 下载 `macos-arm64`；`Intel` 下载 `macos-amd64`。
2. **解压**：双击 `.tar.gz` 自动解压出同名文件夹。
3. **第一次运行会被系统拦住**（应用未签名，属正常现象）：右键点 `worklog` 文件 → 打开 → 再点「打开」；或在「终端」执行一次 `xattr -d com.apple.quarantine ./worklog`。
4. **启动**：打开「终端」，`cd` 到解压出来的目录（把文件夹拖进终端窗口就会自动填好路径），执行一次向导：

   ```bash
   ./setup.sh
   ```

   它会依次问你监听地址、端口、数据目录、前端目录、上传目录、日志模式、是否后台启动、是否打开浏览器，**每步直接回车用默认值即可**；配置存进 `worklog.config.json`，服务随后在后台运行，关掉终端也不会停。

   包里还带四个日常命令：

   ```bash
   ./start.sh      # 按已保存配置后台启动
   ./status.sh     # 看状态、访问地址、PID 与日志位置
   ./restart.sh    # 重启
   ./stop.sh       # 停止
   ```

   > 想一次配好不动脑：`./setup.sh -host 127.0.0.1 -port 8909`；只想前台跑一下看日志：`./worklog -data-dir ./data -web-dir ./static/dist`。
5. **打开使用**：浏览器访问 <http://localhost:8909>。

### 4. 方式三：Linux

1. **看架构**：`uname -m` —— `x86_64` 用 `linux-amd64`，`aarch64` 用 `linux-arm64`。
2. **解压并赋权**：

   ```bash
   tar -xzf techfunway-worklog-v<版本>-linux-amd64.tar.gz
   cd techfunway-worklog-v<版本>-linux-amd64
   chmod +x worklog      # 不写这步会报 Permission denied
   ```

3. **前台试跑**：`./worklog -data-dir ./data -web-dir ./static/dist`，浏览器能打开就说明没问题，`Ctrl + C` 停掉。
4. **不想写 systemd？用包里的向导后台常驻**：`./setup.sh`（连续回车用默认值）即可后台启动；`./status.sh` 看状态、`./stop.sh` 停止。数据与日志都在你选的 `data` 目录里。
   > 注意：`./setup.sh`、`./start.sh` 这些脚本打包时已带可执行权限；如果你的解压工具丢了权限，补一次 `chmod +x *.sh`。
5. **后台常驻（systemd，适合服务器）**：新建 `/etc/systemd/system/worklog.service`：

   ```ini
   [Unit]
   Description=WorkLog 工记
   After=network.target
   
   [Service]
   Type=simple
   WorkingDirectory=/opt/worklog
   ExecStart=/opt/worklog/worklog -data-dir /opt/worklog/data -web-dir /opt/worklog/static/dist
   Restart=always
   RestartSec=3
   User=worklog
   
   [Install]
   WantedBy=multi-user.target
   ```

   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now worklog
   sudo systemctl status worklog      # 看是否 active (running)
   ```

6. **放行端口**：`sudo ufw allow 8909/tcp`（Debian/Ubuntu）或 `sudo firewall-cmd --add-port=8909/tcp --permanent && sudo firewall-cmd --reload`（CentOS/RHEL）。

### 5. 方式四：Docker（推荐 NAS / 服务器）

1. **先装 Docker**：Windows / macOS 装 [Docker Desktop](https://www.docker.com/products/docker-desktop/)，Linux 用 `curl -fsSL https://get.docker.com | sh`。装完等托盘图标变绿，或 `docker info` 能正常输出再继续。
2. **推荐用 compose**：发行目录里已经带了一份 `docker-compose.yml`（每个字段都用中文注释写清楚了）。把 compose 文件和它同级的 `data` 文件夹放在一起，进入该目录执行 `docker compose up -d` 即可；也可以下载发行版附件里的 `docker-compose.v0.9.0.yml`（钉死本版本）或 `docker-compose.latest.yml`（自动更新）。下面是等价的核心内容：

   ```yaml
   services:
     techfunway-worklog:
       image: techfunways/worklog:v0.9.0
       container_name: techfunway-worklog
       ports:
         - "8909:8909"             # 左边是本机端口，右边是容器内端口，别改右边
       volumes:
         - ./data:/app/data             # 默认数据目录：数据库 / 上传 / 日志 / 导出都在本文件旁的 data 文件夹
       environment:
         - ENV=release
         - DATA_DIR=/app/data
       command: ["-data-dir", "/app/data", "-web-dir", "./static/dist"]   # 镜像内前端在 static/dist，已替你带好
       restart: unless-stopped
   ```

   ```bash
   docker compose up -d        # 启动
   docker compose logs -f      # 看日志，Ctrl+C 退出查看（不会停服务）
   docker compose down         # 停止（数据在同级 ./data 文件夹里，不会丢）
   docker compose pull && docker compose up -d   # 升级
   ```

3. **或者一条命令**：

   ```bash
   docker run -d --name techfunway-worklog \
     -p 8909:8909 \
     -v "$PWD/data":/app/data \
     -e ENV=release -e DATA_DIR=/app/data \
     --restart unless-stopped \
     techfunways/worklog:v0.9.0
   ```

4. **端口被占用**：改冒号**左边**的数字，例如 `-p 18909:8909`，然后访问 `http://localhost:18909`。改右边（容器内端口）会导致打不开，这是最常见的错误。
5. **数据在哪**：默认就在 compose 文件旁边的 `data` 文件夹（第一次 `up -d` 自动创建）。里面是数据库、上传、日志和导出文件，**升级时别删**；彻底清空要 `docker compose down` 后手动删 `./data`（`docker compose down -v` 不会删这个绑定目录）。旧版用命名卷 `techfunway-worklog-data` 的用户，按 compose 文件顶部「旧版命名卷迁移」的说明把旧卷数据拷到 `./data` 再启动。

### 6. 方式五：飞牛 fnOS（应用中心安装包）

1. **看 CPU 架构**：飞牛「系统设置 → 关于」里看处理器。Intel / AMD 选 `x86`，ARM 选 `arm64`。
2. **下载** `techfunway-worklog_v<版本>_x86.fpk` 或 `techfunway-worklog_v<版本>_arm64.fpk`。
3. **安装**：飞牛桌面 → 应用中心 → 右上角「手动安装」→ 选择下载的 `.fpk` → 等待完成。
4. **打开**：装好后桌面出现「工记」图标，点开即用。走飞牛统一网关，**不用记端口、不用自己输地址**。
5. **登录**：可以点「使用飞牛 NAS 登录」，也可以普通账号密码注册登录。
6. **数据位置**：存在飞牛的应用数据目录，**卸载应用不会删数据**，重装 / 升级都不丢。

### 7. 子命令：不记参数也能跑（v0.8.0 起）

不知道端口、数据目录、前端目录该填什么？用子命令，让程序问你：

| 命令 | 作用 |
|---|---|
| `worklog setup` | 中文向导逐项确认（直接回车全用默认值），保存 `worklog.config.json`，并默认后台启动 |
| `worklog start` | 按已保存配置后台启动；`start --open` 顺带打开浏览器 |
| `worklog stop` | 停止后台服务（先核对 PID 是不是本应用的进程，不会误杀别的程序） |
| `worklog restart` | 重启后台服务 |
| `worklog status` | 打印运行状态、访问地址、监听地址、数据目录、日志位置与 PID |

- 配置里所有路径都存成**绝对路径**，所以从别的目录执行 `worklog start` 也能找到数据。
- 后台启动会**等健康检查通过**再返回；起不来会打印日志位置方便排查。
- 关闭终端 / 关掉窗口后服务继续运行；`stop` 才是真停。
- 包里对应的快捷入口：Windows 双击 `启动.bat` / `setup.bat` / `停止.bat`；macOS / Linux 用 `./setup.sh`、`./start.sh`、`./stop.sh`、`./restart.sh`、`./status.sh`。
- 原来的前台启动方式（`worklog -port ... -data-dir ...`）、Docker 与飞牛 fnpack 启动方式**完全不变**，升级不影响已有部署。

### 8. 启动参数逐项说明

用 `worklog.exe -help`（macOS / Linux 用 `./worklog -help`）可以随时看到这张表。
| 参数 | 默认值 | 是干什么的 | 什么时候需要改 |
|---|---|---|---|
| `-host` | `0.0.0.0` | 服务绑在哪个网卡地址上。`0.0.0.0` = 本机 + 局域网都能访问 | 只想给本机用、不让局域网别人连时改成 `-host 127.0.0.1`（改完手机就访问不到了） |
| `-port` | `8909` | 服务监听哪个端口，就是浏览器地址里 `:` 后面那个数字 | 端口被别的软件占用时改，例如 `-port 18909`，然后访问 `http://localhost:18909` |
| `-data-dir` | `./data` | **所有数据都放这个文件夹**：数据库、上传的图片、日志、导出的表格 | 想把数据放到别的盘（如 NAS 存储空间、D 盘）时改 |
| `-web-dir` | 自动探测 `./` → `./www` → `./ui` → `./static/dist` | 前端网页所在目录。程序会到这里找 `index.html` 和 `assets` | 出现「前端目录不可用」告警时显式指定；本机压缩包通常是 `./static/dist`，Docker 镜像内也是 `./static/dist`（compose 已带） |
| `-upload-dir` | `<数据目录>/uploads` | 单独指定上传文件的存放位置 | 想把附件和数据库分开放（如附件放大容量盘）时改 |
| `-logmode` | `release` | 日志详细程度；`debug` 会打印每个请求 | 排查问题时临时改成 `debug`，平时别动 |
| `-rate-limit` | `20` | 未登录接口每分钟最多请求几次，防刷（扫码报工接口另有放宽） | 内网自用嫌慢可以设 `0`（不限） |
| `-cors-origin` | `*` | 允许哪些网址跨域调用接口 | 只在做二次开发、前后端分离部署时需要改 |
| `-log-retention-days` | `30` | 日志保留几天，超期自动删 | 想留更久就改大；`0` = 永久保留 |
| `-log-console` | 关（`false`） | 日志是否同时打印到命令行窗口 | 想在窗口里看实时日志就开 `-log-console` |
| `-disable-stats` | 关 | 关闭匿名使用统计上报 | 不想上报任何数据时加这个开关 |
| `-fnos-app` | 关 | 以飞牛统一网关模式运行（走 Unix Socket） | **只在飞牛上由安装包自动加**，手动部署不要用 |
| `-gateway-socket` | 空 | 飞牛网关 Socket 路径（配合 `-fnos-app`） | 同上，飞牛安装包自动填 |
| `-gateway-prefix` | `/app/techfunway-worklog` | 飞牛网关路径前缀（配合 `-fnos-app`） | 同上，一般不改 |
| `-reset-admin-password` | — | 忘记管理员密码时，把第一个管理员密码重置为 `admin123` 后退出 | 忘记密码时用，**用完记得登录改密码** |
| `-version` | — | 打印版本号后退出 | 想知道装的是哪个版本 |
| `-help` / `-h` | — | 打印全部参数说明后退出 | 忘了参数怎么写 |

**环境变量对照表**：同名环境变量优先级**高于**命令行参数（Docker 里就是靠它传参）。

| 环境变量 | 对应参数 | 说明 |
|---|---|---|
| `PORT` | `-port` | 监听端口 |
| `DATA_DIR` | `-data-dir` | 数据目录 |
| `DB_PATH` | 无 | 直接指定数据库文件路径（默认 `<数据目录>/db/worklog.db`） |
| `WEB_DIR` | `-web-dir` | 前端目录 |
| `ENV` | `-logmode` | `release` / `debug` |
| `RATE_LIMIT` | `-rate-limit` | 未登录接口限流 |
| `CORS_ORIGIN` | `-cors-origin` | 允许的跨域来源 |
| `LOG_RETENTION_DAYS` | `-log-retention-days` | 日志保留天数 |
| `LOG_CONSOLE` | `-log-console` | `true` / `false` |
| `DISABLE_STATS` | `-disable-stats` | 设 `1` 或 `true` 关闭统计上报 |

**常用组合示例**（每条都写明做了什么）：

```bat
:: Windows：换成 18909 端口，数据放 D 盘（避开系统盘）
worklog.exe -port 18909 -data-dir D:\worklog-data -web-dir .\static\dist
```

```bash
# macOS / Linux：换端口 + 打开调试日志（排查问题时用）
./worklog -port 18909 -data-dir ./data -web-dir ./static/dist -logmode debug

# 只想知道版本
./worklog -version
```

### 9. 数据存在哪、怎么备份、怎么升级

数据全部在 `-data-dir` 指定的目录里（默认 `./data`）：

```
data/
├── db/worklog.db     ← 数据库（工人、记工、借支、结算、考勤全在这）
├── uploads/          ← 上传的图片与附件
├── exports/          ← 应用内「导出 Excel / 考勤图片」保存到这里（可在系统配置改导出目录）
│   └── pictures/     ← 考勤表图片
├── logs/             ← 运行日志
└── backups/          ← 应用内「备份」生成的快照
```

- **备份**：停服务后把整个 `data` 目录复制走即可；也可以在应用内「数据备份」页导出 CSV / JSON 或下载数据库快照（`.db`）。
- **恢复**：应用内「数据备份 → 恢复」可以从**本地上传**一个备份文件恢复，恢复前会自动做一次安全快照。替换文件失败会自动回滚并重启；若替换成功但重启/迁移失败，按页面响应或日志中的 `pre_restore_backup` 文件名手动恢复快照后重启。换电脑迁移就用这个。
- **升级**：替换掉 `worklog` 二进制与 `static` 目录（Docker 用 `docker compose pull && up -d`），**`data` 目录一个字都不要动**，重启后自动迁移数据库结构，数据不会丢。

### 10. 常见问题

**① 双击 `worklog.exe` 没反应 / 窗口一闪就没了**
→ 它是后台服务，不是桌面软件，双击不带界面。请用 `启动.bat` 启动；想看报错就在该目录开命令行运行 `worklog.exe`，窗口会停住并打印错误。

**② 能启动，但浏览器打开显示 `404 page not found`（最常见）**
→ 先看终端有没有「前端目录不可用」告警。程序通常会自动找到发行包里的 `static/dist`；如果没找到，把命令补上 `-web-dir ./static/dist`（Windows 为 `-web-dir .\static\dist`）重启，并确认 `static` 文件夹和 `worklog.exe` 在同一级。路径含中文或空格时，用引号包起来，例如 `-web-dir "D:\工记\static\dist"`。

**③ 提示端口被占用（`address already in use` / `bind: address already in use`）**
→ 8909 被别的程序占了。换一个端口启动：`worklog.exe -port 18909`，然后访问 `http://localhost:18909`。

**④ 忘记管理员密码**
→ 在数据目录所在机器上执行 `worklog -data-dir ./data -reset-admin-password`，会把第一次注册的超级管理员密码重置为 `admin123`，登录后请立刻改掉。超级管理员账号受保护，后台的「重置密码」按钮不作用于它。

**⑤ 手机怎么访问**
→ 手机和电脑连**同一个 WiFi**，在手机浏览器打开 `http://<电脑的局域网IP>:8909`，例如 `http://192.0.2.10:8909`。查本机 IP：Windows 命令行输入 `ipconfig`，找「IPv4 地址」；macOS / Linux 用 `ifconfig` 或 `ip addr`。

**⑥ Windows 防火墙拦住 / 手机打不开**
→ 第一次启动时如果弹出「是否允许访问网络」，一定要点**允许**。已经点了拒绝的话，去「Windows 安全中心 → 防火墙和网络保护 → 允许应用通过防火墙」里把 `worklog.exe` 勾上（专用网络即可）。

**⑦ 升级会不会丢数据**
→ 不会，只要不动 `data` 目录。升级只替换程序与前端文件。


## 技术栈

- 后端：Go、Gin、GORM、SQLite（WAL），模块化应用注册（`server/worklog/`）
- 前端：Vue 3、TypeScript、Vite、Pinia、Tailwind CSS，深浅色双主题
- 默认端口：`8909`；默认数据库路径：`data/db/worklog.db`

## 本地运行

```bash
make dev        # 构建前后端并启动（模拟生产目录结构）
# 或分别构建
make build      # 前端 + 后端
./worklog -data-dir ./data -port 8909
```

## 飞牛 fnOS 打包

```bash
make fnpack    # 产出 release/<版本>/techfunway-worklog.fpk（amd64 + arm64）
```

## 文档

| 文档 | 内容 |
|---|---|
| [docs/05-使用指南.md](docs/05-使用指南.md) | **怎么用**：上手、记工、扫码报工与审核、批量报工、考勤对工与导出、结算、备份恢复、常见问题 |
| [docs/01-需求分析.md](docs/01-需求分析.md) | 需求与场景边界 |
| [docs/02-概要设计.md](docs/02-概要设计.md) | 模块划分与接口形态 |
| [docs/03-详细设计.md](docs/03-详细设计.md) | 数据模型与实现说明 |
| [docs/04-角色与考勤设计.md](docs/04-角色与考勤设计.md) | 角色权限、班组与考勤日历设计 |
| [CHANGELOG.md](CHANGELOG.md) | 各版本更新日志 |

## 支持作者

如果工记帮到了你，欢迎微信扫码按你认可的价值支持：

<p align="center">
  <img src="web/src/assets/donate-wechat.png" alt="微信收款码" width="240" />
</p>

应用内的赞赏入口（顶部横幅「支持作者」、偏好设置、收款码弹窗）随时可用；支持记录按版本号记忆，升级到新版本后会再次提醒。不支持也不影响使用，全凭自愿。