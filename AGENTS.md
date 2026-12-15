# S参数PowerSum串扰计算

## 概况与交付

`psxt_cal` · v1.2.17 · Windows x64。Go 1.27.3 起，MyGo v1.0.0-beta.10 原生桌面 UI。工具只读一个 Touchstone 单端网络，按所选端口计算串扰功率和。默认在主窗口自计算绘制，也可在独立的 Cadence GUI 中计算。按用户指定的工作模式实施改动，Cadence 加载和计算流程以 v1.2.1 为兼容基准。

- `mygo.json` 提供产品名、版本、图标和许可标识。`main.go` 读取嵌入的清单，初始化应用；「关于」和 `--licenses` 共用 `licenses.go` 汇总的项目许可与第三方声明。公开用法见 [README.md](README.md)。
- 唯一打包入口为 `pwsh -NoProfile -File .\build.ps1`（PowerShell 7），公开构建加 `-Public`。脚本通过锁定版本的原版 `go tool mygo build` 指定 `windows/amd64` 并跳过安装包。统一使用 `-trimpath -ldflags="-s -w"`，模块只读，关闭 VCS 信息嵌入；升级时核对 MyGo 实际传给 Go 的参数。
- 使用 Go 默认并行度，按构建类型分别复用项目缓存，显式 `-Clean` 只清理当前类型。脚本显示缓存位置、编译和总耗时，先检查临时包中的主程序非空且无意外附带项，再替换交付目录。交付为单 EXE，目录及程序主名均为 `<name>-v<version>`。遇到额外文件时先核实用途，替换失败时优先恢复原目录。

## 规则与限制

- `S1[响应,激励]` 必须对应本次加载的单端矩阵。计算只用一基位置；工程 ID、物理名和差分通道注释均不能决定矩阵下标或极性。拒绝 `[Mixed-Mode Order]` 和已识别的厂商、端口数或映射冲突。
- 读到端口和首个频率只表明抬头可识别。`Document.Unchanged` 比较文件身份、大小和修改时间。本地读取前后检查，Cadence 在发送加载任务前和加载成功后检查。文件有变须重新加载。
- Cadence 只控制本工具启动的可见实例，禁止接管已有窗口或按进程名终止。脚本入口、许可证、消息循环和表达式解析以目标版本为准；禁止用替身 EXE 联调。唯一网络的路径检查无法确认同路径重新导入后的 `S1` 编号或活动视图，须保持原网络和视图。
- 进程启动、任务发送、接收确认、单次 API 返回、任务完成、连接断开、进程退出是不同事件。发送中断或会话丢失后结果未知，不自动重发。Go 端命令窗展示已发请求对应的调用文本，实际执行以宿主回报为准。命令超过 100 万字符时，在末尾 80 万字符中按完整命令边界截取；`TextBuffer` 使用 rune 索引，超长单条命令标明截断。
- 设置仅驻内存。启动默认自计算绘制，切入 Cadence 清空文件和选择；切回本地先关闭工具启动的实例，再沿用已识别的文档和选择、恢复文件阻抗。切换与重载前需保存宿主结果。

## 设计与决策

### 文件、端口与计算输入

- `ReadPorts` 按 `.sNp` 识别 1–65535 个端口，在 64 MiB 抬头限制内记录数据偏移、首频率所在位置、文件信息、矩阵格式和参考阻抗解析结果。Cadence 从 `!Generated from:` 后的主表按行序取完整名，跳过辅助表和差分引用；Ansys 按 `Port[k]` 归位；ADS 矩阵列标签和无物理注释的输入显示一基位置。
- 本地 `Read` 在加载阶段报告参考阻抗错误，格式和完整矩阵检查延迟到计算。Cadence 用 `ReadPorts`，本地阻抗解析错误不阻止宿主导入，切回本地时需重新满足阻抗校验。
- UI 维护每列的勾选序列和排名，按数量控制「计算」按钮。提交时复制端口切片，两个后端共用 `Selection.Validate` 校验模式、范围、重复、角色互斥和数量。单端 Victim 恰好一个，差分恰好两个；至少选一列攻击端口，差分时各列独立按勾选顺序两两配对，先正后负。切回单端只保留首个 Victim。

### 本地读取、计算与峰值

1. 端口、模式或阻抗变化取消旧任务并清图，通过校验后延迟 180 毫秒重算。读取和计算并行度分别设置，默认取 `runtime.NumCPU()`，按次快照。后台任务通过 `Window.Update` 返回，`generation` 和关闭状态过滤过期结果。`localBusy` 与加载、Cadence 计算及替换会话的 `operation` 分开维护。
2. `formulas.go` 只放三条曲线和两种耦合量的单行数学表达式及中文说明，修改后重新构建。读矩阵前，`expression.go` 和 `formula_plan.go` 解析当前耦合式及 `Available` 指定的曲线；每个 `psum` 只汇总一组输入，相同的标准线性功率和复用。单列只编译、求值和检查该列曲线。
3. `readBatches` 分块并行解析，跨块行归起始字节所在块，按文件顺序保留行界。首行含频率，续行仅含完整数值对，不得跨频点。Full 每频点含 `1 + 2N²` 个标量，Lower / Upper 含 `1 + N(N+1)` 个，三角格式按对称矩阵还原。双端口 Full 默认 `21_12`。频率换算至 Hz，RI、MA、DB 转复数。检查非负递增、逐行奇偶性、频点宽度和声明频点数。遇 `[Noise Data]` 或 `[End]` 结束网络段。
4. 原阻抗路径只保存选定元素；重归一化先处理全矩阵再提取。`ReadSelected` 每批借出最多 256 个频点、16 MiB 选定复数，`appendBatch` 等待并行求值完成后按序追加峰值索引。跨批仅保留结果，最多 4,194,304 个频点，失败丢弃整次结果。差分按 `Spp, Spn, Snp, Snn` 顺序取值，先算 `0.5*(Spp-Spn-Snp+Snn)`，单端直接取 S。各列求模平方和再取 `10·log₁₀`；两列都非空才计算线性功率相加后转 dB 的 PSXT。
5. `Result` 保存各曲线的前缀最大值索引，相等时保留首次出现的频点。`Maxima` 二分查找 Mark 上限，向上放宽两个浮点步长以容纳单位换算舍入。统计基于原采样点，独立于视野和可见性。零功率保留负无穷并断开折线，NaN 或正无穷报错。

### Cadence 加载、计算与退出

1. 每次加载新建实例以隔离 `S1`。沿用固定 `-py` 入口：按内容摘要命名、原子发布，核对已有文件并在建立连接时持有只读句柄，`Open` 返回时释放。`bootstrap.py` 校验并加载固定的 `worker.py`。业务代码与独立任务帧通过认证的本机连接传递，路径和表达式作为数据发送。单次任务限制 16 MiB，Go 接收回报上限 64 KiB。
2. 首个加载任务在脚本主线程同步执行。`import curvedb` 后依次调用 `load_curve_files`、`find_network`、`select_matrix_element`、`get_view_manager`、`display_all_curves(False, {'Network': path})`。加载阶段发送 `received` 和五组 `calling` / `returned`，不等逐步 ACK。最后检查并首次调用 `sigrity.yield_to_ui()`，启动收包线程后才发 `done`；交互通道初始化失败则发 `loaded_only`，保留网络，禁用计算。
3. Go 等入口回连约 120 秒；加载事件间隔超过 30 秒时，若某条调用尚未返回则继续提示等待，否则断开。计算发送成功后最多等 5 分钟，检查任务号、零步骤及 `done`、`error` 或 `network_changed`。超时或网络核验失败断开控制通道，保留进程归属。等待弹窗在任务结束或「停止等待」时收起；断连后可能仍有调用在执行。
4. `Build` 按 Go 可用并行度生成各路贡献，按原顺序合并。令 P 为未乘系数的各路模平方和，单端输出 `Sqrt(P)`，差分三条公式统一使用 `0.5*Sqrt(P)`，禁止在根号后追加 `/2`。PSXT 直接合并两列原始项，避免中间曲线名引用。宿主使用幅度 dB 轴。
5. 收包线程只校验和排队。脚本主线程每次计算重新 `import curvedb`、取得 `viewMgr`，按 PSFEXT、PSNEXT、PSXT 顺序逐条删除旧曲线；有对应结果时紧接着创建。空闲及计算调用前后让出 UI。取得视图、每次删除和创建前，`Host.call` 在让出 UI 后核对 `curvedb.get_loaded_networks()` 仅有一项且 `file_path_name` 规范化后匹配初始绝对路径；失败则中止后续调用。普通计算异常不回滚，回报错误后可处理下一请求；消息循环结束则退出会话。
6. `cadenceLaunch.ready` 在启动尝试结束时发布会话，即使连接失败也保留已启动进程的归属。`Session.Done()` 表示控制通道结束，`cmd.Wait()` 才提供进程退出信息。重载或切回本地时，启动中先取消等待；已连接时请求 `shutdown`（`sigrity.exit(False)`），最多等 10 秒。无法发送或超时只按原进程句柄终止，再等最多 5 秒确认。重载确认退出后才打开文件选择器。
7. 关闭主窗口先确认，默认「取消」。有启动记录时提示联动退出；确认后立即隐藏主窗与调试窗，正常退出宽限期缩短到 250 毫秒，重载中关闭也使用该期限。强制终止请求成功即可退出工具，关闭失败时恢复窗口并提示对应 PID。

#### Cadence 表达式兼容依据

- **差分系数**：在目标 Cadence 的 `S Amplitude (dB)` 轴上，以 `P = real(S1[1,23])^2+imag(S1[1,23])^2` 对照，`Sqrt(P)/2` 实测仅下降约 3 dB，`0.5*Sqrt(P)` 下降约 6 dB，符合幅度减半应下降 6.0206 dB 的预期。跨工具核对时需统一端口配对、参考阻抗和频点。Victim `1/2`、FEXT `23/24、25/26、27/28` 在 26.56 GHz 曾相差 3.0094 dB（−61.7106 与 −64.72 dB），修正后的全频段一致性仍需目标环境验证。
- **PSXT 展开**：单端 Victim `1`、FEXT `18、19`、NEXT `4、5` 时，目标版本曾拒绝 `real(PSNEXT)` 和 `imag(PSFEXT)`，报 `Wildcard signs are misused!`。因此总串扰表达式直接使用原始矩阵项。此前 2000 组数值对照支持数学等价性，目标版本的表达式解析和绘图仍需实测。

### 界面与交互

- 端口表区分临时多选和计算角色：浅蓝底为选区（Ctrl 点选、Shift 范围、Ctrl+A 全选），序号和注释名用粗体角色色（Victim 蓝、FEXT 红、NEXT 亮绿）。名称列右对齐，按全部名称和标题测宽，支持拖动列边界；表格保留行分隔线。换载重建行选区和勾选状态。
- 选中行的单元格与空白区共用右键菜单；Victim 满额仍可右键，左键在勾选回调中校验。三态表头操作整列，批量分配保留目标列原序，按列表顺序追加。Victim 只补足空位，满额显示全选，再点清空。差分格内显示对号和极性。
- 本地工作区两条竖向分隔条可拖动，优先保留手调宽度。双击左侧恢复按五列宽度自适应，双击右侧恢复功能设置栏 196 DIP。右栏独立滚动，提供阻抗、Mark、曲线粗细（0.5–5.0，默认 1.7）、图表字号（9–18，默认 13）和图表自适应缩放。
- 绘图和指针交互共用按字号度量的居中 16:10 区域。频率（GHz）和串扰（dB）标题沿轴居中，刻度按可见范围和可用空间取 5 的整数倍。绘图区左上角的图例按上方勾选状态显示同色短线和名称（PSFEXT 红、PSNEXT 绿、PSXT 蓝），随图表字号调整，峰值标签避让图例。滚轮以指针为中心缩放（上限 128 倍），中键双轴平移；自适应或结果变化重置视野。
- 左键水平拖动 Mark 虚线时按当前横轴反算 GHz，更新输入框和区间峰值，清空恢复全频段。图内只标注可见峰值，同色数字框和箭头避让曲线与标签，密集时移至顶部。Mark 和图例开关属于应用状态，换文件沿用。绘制回调读 `Peek`，响应式依赖由 `Effect` 触发重绘。
- 主窗口默认最大化，还原初始尺寸 1280×946。状态日志按字体度量预留标题和三行高度，分隔条可拖动、双击恢复。各窗口滚动条悬停显示，移开约 1.2 秒后取消常显，销毁时清理计时器。共用沉浸式标题栏、系统控制按钮和四端口耦合图标。主窗口提供「关于」入口。
- 仅模式下拉框显示「自计算绘制（推荐）」。全局缩放作用于各窗口原生内容（80%–130%），透明度只作用于主窗口（0%–80%，默认不透明）。Cadence 模式首次启用时主窗与独立黑底调试窗默认置顶，切回本地取消置顶，重新切入时沿用选择。调试窗只显示业务命令，排除连接帧和中转脚本。

### 本地参考阻抗

- `reference.go` 按 `[Reference]`（N 个）、选项行 `R`（1 或 N 个）、默认 50 Ω 的优先级识别正实数参考阻抗。`impedance.go` 提供本地统一目标值和恢复原值；换文件重置。差分模式也输入单端值。Cadence 直接加载原文件。
- `normalize.go` 用目标值 0 表示保留各端口文件值。改变阻抗时逐端口做功率波参考变换，保留未勾选端口的反射和耦合贡献。每频点需 `16 × N²` 字节，单批完整矩阵上限 256 MiB，最多 4096 端口。解析缓冲区、批内选定项与曲线结果另计。阻抗比超出精度、变换分母奇异或矩阵非有限时停止。此前用独立波方程核对 500 组矩阵，最大绝对残差约 4.44×10⁻¹⁶。

### Cadence 业务命令样例

以下片段用于核对 API 顺序与表达式。加载示例中 `path` 表示所选 32 端口文件的绝对路径。实际调用由 `worker.py` 执行，包含返回值检查和异常处理。

```python
import curvedb
curvedb.load_curve_files([path])
network = curvedb.find_network(path)
network.select_matrix_element({'SubMatrixCols' : '1-32', 'Method' : curvedb.MatrixMethod.ADD, 'CurveSet' : 'SZY', 'MatrixType' : 'SubMatrix', 'SubMatrixRows' : '1-32'})
viewMgr = curvedb.get_view_manager()
viewMgr.display_all_curves(False, {'Network': path})
```

**单端**：Victim `1`，FEXT `5、6`，NEXT `7、8`。

```python
import curvedb
viewMgr = curvedb.get_view_manager()
curvedb.delete_curves({'Curve' : ['PSFEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSFEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,5])^2+imag(S1[1,5])^2+real(S1[1,6])^2+imag(S1[1,6])^2)'})
curvedb.delete_curves({'Curve' : ['PSNEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSNEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,7])^2+imag(S1[1,7])^2+real(S1[1,8])^2+imag(S1[1,8])^2)'})
curvedb.delete_curves({'Curve' : ['PSXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,5])^2+imag(S1[1,5])^2+real(S1[1,6])^2+imag(S1[1,6])^2+real(S1[1,7])^2+imag(S1[1,7])^2+real(S1[1,8])^2+imag(S1[1,8])^2)'})
```

**差分**：Victim `1/2`，FEXT `3/4、5/6`，NEXT `9/10、11/12`。

```python
import curvedb
viewMgr = curvedb.get_view_manager()
curvedb.delete_curves({'Curve' : ['PSFEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSFEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : '0.5*Sqrt(real(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+imag(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+real(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+imag(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2)'})
curvedb.delete_curves({'Curve' : ['PSNEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSNEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : '0.5*Sqrt(real(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+imag(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+real(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2+imag(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2)'})
curvedb.delete_curves({'Curve' : ['PSXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : '0.5*Sqrt(real(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+imag(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+real(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+imag(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+real(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+imag(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+real(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2+imag(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2)'})
```

**宿主 Mark API 参考**：当前 Mark 控件只作用于本地图表。以下为 Cadence 侧 8 GHz 竖线示例，未接入当前计算流程。首次创建时直接添加，替换已有标记时先用原句柄清除。

```python
import curvedb
viewMgr = curvedb.get_view_manager()
marker = viewMgr.add_marker({'Type': curvedb.PlotDataType.MARKER, 'ViewType': curvedb.PlotViewType.LINE, 'Direction': curvedb.DirectionType.VERTICAL, 'Ref': 8000000000})
marker.set_property({'LineWidth': 0, 'ShowYValue': False})
```

清除时使用同一视图中已创建的 `marker`：

```python
import curvedb
viewMgr = curvedb.get_view_manager()
viewMgr.delete_marker(marker)
```

以上计算片段省略了每次操作前重复的路径核对。导入后，计算时按以下顺序取得视图；删除、创建曲线前也分别调用 `check_network`：

```python
import os
import curvedb
expected = os.path.normcase(os.path.normpath(path))  # 来自首次加载
check_network(expected)  # worker.py：检查唯一网络和 file_path_name
viewMgr = curvedb.get_view_manager()
```

## 资料地图

```text
.
├── README.md / AGENTS.md        # 用户手册与项目约定
├── main.go / licenses.go        # 应用入口与内嵌许可证
├── mygo.json / go.mod / go.sum  # 产品清单、工具和依赖版本及校验和
├── build.ps1                    # 唯一 Windows 打包入口与单文件交付检查
├── assets/                      # 图标 icon.svg、icon.png 与 README 截图 main-window.png
├── internal/
│   ├── touchstone/              # 抬头与端口映射、阻抗识别、矩阵读取及换算
│   ├── calculation/             # 选择校验、公式编译、功率和与峰值、Cadence 表达式
│   ├── cadence/                 # 安装探测、固定入口、会话与消息、宿主调用
│   └── desktop/                 # 调度与窗口、端口表、设置、日志、曲线和 Mark
└── LICENSE / third_party/       # 项目许可、改编及第三方声明
```
