# S参数串扰功率和计算 for Cadence Sigrity

## 概况与交付

Windows x64 的 Go + MyGo 原生桌面工具。选择一个 Touchstone 网络，在外部 Cadence GUI 中按所选攻击列生成远端、近端功率和曲线；两列均选择时再生成总串扰曲线。交付形态为独立单 EXE；版本和产品信息以 `mygo.json` 为准。源文件不改写，结果留在 Cadence 的活动视图中。所有构建仅通过 `pwsh -NoProfile -File .\build.ps1` 完成；默认输出到 `.local`，公开构建使用 `-Public` 参数，不提供 CMD 入口。

## 规则与限制

- `S1[响应,激励]` 必须是所加载文件的单端矩阵。仅按矩阵一基位置计算，不取注释名里的工程编号，不从物理名推断正负极。对脚本选项、许可证、GUI 消息循环及表达式兼容性的判断以目标 Cadence 版本为准。
- 只向本工具打开的会话发送固定类型任务，不接管既有进程、不隐藏窗口。重新加载和关闭主窗口共用异步退出流程：启动中取消等待并取得进程句柄，已连接时优先请求正常退出，无法发送或超时仅结束本次启动的进程。重载需确认旧进程退出后再选文件。关闭主窗口时始终先提示会同时关闭本工具启动的 Cadence 窗口。默认「取消」并继续当前操作，选择「关闭」后立即隐藏工具及调试窗，给 Cadence 250 毫秒正常退出，超时后按原进程句柄终止，终止请求成功即退出工具；重载中关闭也使用此期限。不得按进程名关闭用户的其他实例。不能把启动、已接收、单次调用返回或连接断开当作任务完成。不得使用替身 EXE 作联调。
- 只读识别 Touchstone 抬头和第一项网络频率；不宣称检验过完整频点或完整矩阵。命令中的路径和表达式为数据，不拼入 Python 源码。

## 设计与决策

1. 端口映射保留完整注释：Cadence 取主表行序，Ansys 按编号映射，未提供名称时显示位置编号。区分矩阵元标签、主表、辅助表和差分引用；已知计数冲突时停止。
2. 每次加载新建可见的 Cadence 会话以隔离 `S1`。首次调用原子释放按内容寻址的固定 `-py` 入口；验证缓存后锁定并交给 Cadence。认证的本机连接只传递已固定摘要的业务代码和独立任务帧。与 `snp_ports_modify` 的加载入口一致，固定 `-py` 脚本直接接收首个加载任务，`import curvedb` 后依次同步调用 `load_curve_files`、`find_network`、`select_matrix_element`、`get_view_manager`、`display_all_curves(False, {'Network': path})`。加载进度单向回报，不等待 GUI 定时器或逐步日志确认；最后一条 API 返回后才报告完成。Go 在同一连接上串行提交计算请求，在后台等待与任务号匹配的最终回报。加载和计算期间主窗口显示等待弹窗，任务结束或停止等待时自动收起。Cadence 收包线程只校验并按序排队，不调用 Cadence API；`-py` 脚本主线程依序执行曲线命令，并在每次 Cadence API 调用前后调用官方 `sigrity.yield_to_ui()` 处理窗口消息。计算不重新加载网络，不交换逐步 ACK；所有曲线调用返回后发送一次 done，计算异常时发送 error。脚本输出保留调用前后状态，计算异常后继续处理下一个请求。连接中断不重发，也不关闭 Cadence。
3. Victim 限额、角色互斥和每列的有序勾选都由 Go 维护；Victim 必选，FEXT / NEXT 至少选择一列，差分时各列端口数为偶数并按勾选顺序组对，在表中标出对号 / 极性。每个攻击贡献并行准备，按原配对序合并。令 P 为各路未归一化复数耦合量的模平方和。单端用 `Sqrt(P)`，差分 PSFEXT、PSNEXT、PSXT 一律用 `0.5*Sqrt(P)`，只在开头归一化一次，禁止在根号后追加 `/2`。仅为已选攻击列生成对应曲线，两列都非空时才由全部原始耦合项直接生成 PSXT，不在表达式中引用 PSFEXT / PSNEXT 中间曲线名；按 PSFEXT、PSNEXT、PSXT 顺序逐条删除旧结果；有对应选择时紧接着创建该曲线，所有 API 调用串行执行。
4. 端口表以浅色行底区分临时多选（Ctrl 点选、Shift 范围、Ctrl+A 全选），以序号和注释名文字区分已勾选角色（Victim 蓝、FEXT 红、NEXT 绿）。右键作用于选中行，三态表头作用于整列；批量设置保留该列既有顺序，按列表顺序追加新端口。Victim 优先保留原勾选，仅补至单端 1 个、差分 2 个，达到上限即显示全选，再点清空。每次换载重建行选区和勾选状态。
5. 模式与端口选择同屏；主窗口默认尺寸为 990×946，状态日志按实际字体度量默认显示标题和 3 条命令的高度，上方列表占据剩余空间，分隔条可拖动调整、双击恢复；设置仅驻内存。主窗口、设置页、关于弹窗和调试命令窗的横向、纵向滚动条在指针悬停或拖动时显示，移开约 1.2 秒后自动隐藏。注释名列右对齐，按全部注释与列标题的真实排版宽度设置初始列宽，允许手动拖动调整；表格行显示分隔线。设置页不重复提供关于按钮。窗口默认置顶，置顶时按钮显示「窗口置顶」，非置顶时显示「未置顶」，点击切换实际状态。置顶按钮右侧的透明度滑块仅调节主窗口，范围 0%–80%，启动时为 0%（完全不透明）。设置页提供调试模式开关，打开独立黑底命令窗，仅记录实际传给 Cadence 的业务 API 调用，不记录连接帧或中转脚本；公式准备自动使用 Go 的可用并行度，不提供线程数设置。调用前取设置快照，所有 UI 状态回到窗口线程更新；每次加载有独立代号，不接收旧会话的状态更新。软件版本、第三方调用声明和许可全文共用同一「关于」只读区。

## 验证记录

- v1.1.7 差分归一化：用户在目标 Cadence 的 `S Amplitude (dB)` 下以 `P = real(S1[1,23])^2+imag(S1[1,23])^2` 对照，`Sqrt(P)/2` 比 `Sqrt(P)` 低约 3 dB，`0.5*Sqrt(P)` 低约 6 dB。标准 SDD 幅度乘 0.5 应下降 6.0206 dB，故采用前置乘法。原始功率和为 `10*log10(Σ|Sdd|²)`，ADS 使用相同配对及归一化的差分参数时与此等价。复测用 Victim 1/2、FEXT 23/24、25/26、27/28；26.56 GHz 原读数 −61.7106 与 −64.72 dB 相差 3.0094 dB，修正后的全频段对照待实测。

- v1.1.5 主窗口端口表和状态日志、设置页、关于弹窗及调试命令窗的横向、纵向滚动条改为共用悬停显隐逻辑：指针进入立即显示，移开约 1.2 秒后隐藏，重新进入取消待隐藏任务，拖动保留 MyGo 原生行为，弹窗销毁时取消计时。Go vet 首次因工具进程启动后被挂起而停止，重试通过；MyGo vet、全包编译测试和本地单 EXE 构建通过。按构建后测试约束未启动 EXE，未实测滚动条界面行为，未加载 S 参数、未启动 Cadence、未执行计算。
- v1.1.4 主窗口默认尺寸由 990×860 增高 10% 至 990×946；垂直分栏改为记录下方日志区域的实际高度，按标题和 3 条命令的字体度量及现有内边距设置默认值，上方列表占据剩余空间，分隔条拖动与双击恢复保留。Go vet、MyGo vet、全包编译测试、Python 语法检查和本地单 EXE 构建通过。真实原生界面测得窗口 990×946、单条命令连内边距高 20、日志列表高 65，可容纳 3 条且不足 4 条；主进程以退出码 0 结束。未加载 S 参数、未启动 Cadence、未执行计算。
- v1.1.3 设置页移除重复的「关于」按钮；端口注释列使用 `ui.Context.ShapeText` 按当前字体测量全部注释与列标题，加单元格左右留白作为初始宽度，保留手动调整。Go vet、MyGo vet、全包编译测试、Python 语法检查和本地单 EXE 构建通过。真实原生界面确认设置页无「关于」按钮；以短、长两组临时 Touchstone 抬头验证注释列宽由 128 调整为 535，序号列 72、Victim 列 98 保持不变，主进程以退出码 0 结束。测试使用不存在的 Cadence 路径在校验阶段停止，未启动 Cadence、未执行计算。
- v1.1.2 修复关闭主窗口后本工具进程可能仍驻留的问题：原关闭回调仅取消后台上下文，依赖框架销毁全部窗口并结束消息循环；现改为关闭确认后直接调用 MyGo 应用级退出，销毁剩余窗口并结束本工具进程，不终止 Cadence。正式单 EXE 以真实鼠标操作验证空主窗口、关闭设置弹窗后退出、调试窗保持打开时退出三种场景，测试 PID 均在 5 秒内以退出码 0 结束。旧版相同真实鼠标路径也能正常退出，偶发旧问题未获稳定复现。未加载 S 参数、未启动 Cadence、未执行业务计算。

- v1.0.5 用户实测 32 端口文件加载完成，单端 Victim 1、FEXT 18/19、NEXT 空时，点击计算后 Cadence 无响应。发送日志无法定位具体 API。v1.0.6 在接口模拟中用同一认证连接运行五个计算请求，核对了加载线程上的曲线调用顺序、单列和双列公式、空闲让出 UI、异常后继续下一请求和计算零回执。v1.1.0 将计算任务显式建模为 PSFEXT、PSNEXT、PSXT 三个更新槽，双列选择包含 PSXT 创建参数；另加入会话 PID 级重载关闭、命令调试窗和窗口布局/置顶控制。
- v1.1.0 用户实测单端 Victim 1、FEXT 18/19、NEXT 4/5 时，PSFEXT 和 PSNEXT 调用返回，PSXT 的 `real(PSNEXT)` / `imag(PSFEXT)` 中间曲线引用被目标 Cadence 拒绝，报 `Wildcard signs are misused!`。v1.1.1 改为由全部原始耦合项直接生成 PSXT，调试开关移入设置页并移除线程数设置；MyGo 静态检查、全包编译、2000 组单端/差分数值等价检查及相同端口组合的调用顺序模拟通过。目标 Cadence 的实际解析和曲线仍待用户复测。
- v1.0.0 正式单 EXE 已做一次仅限界面的真实启动，并已关闭。两台显示器均为 2560×1440、100% 缩放；同一主窗口在 690×475、974×691、1390×880 三种客户区尺寸下，端口注释列和表格高度随窗口变化，主要控件未超出客户区。设置与关于弹窗可缩放，较小设置窗口的末尾说明需滚动查看。
- 该检查未确认手动拖动列宽、列表与日志分隔条的效果，也未验证不同 DPI 或系统文字缩放。未加载 S 参数、未计算、未启动 Cadence；不作为业务联调证据。

## 资料地图

```text
.
├── README.md / AGENTS.md       # 用户手册 / 项目约定
├── main.go / licenses.go      # 窗口入口与内嵌许可证
├── mygo.json / go.mod / go.sum # 产品信息与锁定的工具链依赖
├── build.ps1                  # 唯一 Windows 构建入口及单文件交付
├── assets/                    # 产品图标
├── internal/
│   ├── touchstone/            # 只读抬头与端口位置
│   ├── calculation/           # 选择校验与表达式生成
│   ├── cadence/               # 可见会话、固定入口、消息认证和宿主调用
│   └── desktop/               # 表格、选择状态、日志和弹窗
└── LICENSE / third_party/     # 项目许可、改编及第三方声明
```



## 以下是命令样例
```
import curvedb
curvedb.load_curve_files([r'.S32P'])
network = curvedb.find_network(r'.S32P')
network.select_matrix_element({'SubMatrixCols' : '1-32', 'Method' : curvedb.MatrixMethod.ADD, 'CurveSet' : 'SZY', 'MatrixType' : 'SubMatrix', 'SubMatrixRows' : '1-32'})
viewMgr = curvedb.get_view_manager()
viewMgr.display_all_curves(False, {'Network' : r'.S32P'})
```
以下假设单端模式下，Victim端口是1，FEXT端口是5和6，NEXT端口是7,8 情况下的命令
```
import curvedb
viewMgr = curvedb.get_view_manager()
curvedb.delete_curves({'Curve' : ['PSFEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSFEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,5])^2+imag(S1[1,5])^2+real(S1[1,6])^2+imag(S1[1,6])^2)'})
curvedb.delete_curves({'Curve' : ['PSNEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSNEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,7])^2+imag(S1[1,7])^2+real(S1[1,8])^2+imag(S1[1,8])^2)'})
curvedb.delete_curves({'Curve' : ['PSXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,5])^2+imag(S1[1,5])^2+real(S1[1,6])^2+imag(S1[1,6])^2+real(S1[1,7])^2+imag(S1[1,7])^2+real(S1[1,8])^2+imag(S1[1,8])^2)'})
```

以下假设差分模式下，Victim端口是1/2，FEXT端口是3/4 和5/6，NEXT端口是9/10 和11/12 情况下的命令
```
import curvedb
viewMgr = curvedb.get_view_manager()
curvedb.delete_curves({'Curve' : ['PSFEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSFEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : '0.5*Sqrt(real(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+imag(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+real(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+imag(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2)'})
curvedb.delete_curves({'Curve' : ['PSNEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSNEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : '0.5*Sqrt(real(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+imag(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+real(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2+imag(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2)'})
curvedb.delete_curves({'Curve' : ['PSXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : '0.5*Sqrt(real(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+imag(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+real(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+imag(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+real(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+imag(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+real(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2+imag(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2)'})
```

加入mark点
```
import curvedb
viewMgr = curvedb.get_view_manager()
viewMgr.delete_marker(marker)
marker = viewMgr.add_marker({'Type' : curvedb.PlotDataType.MARKER, 'ViewType' : curvedb.PlotViewType.LINE, 'Direction' : curvedb.DirectionType.VERTICAL, 'Ref' : 8000000000})
marker.set_property({'LineWidth' : 0, 'ShowYValue' : False})
```
清除mark点
```
import curvedb
viewMgr = curvedb.get_view_manager()
viewMgr.delete_marker(marker)
```


在已经导入s参数的情况下，每次传递命令必须包含
```
import curvedb
viewMgr = curvedb.get_view_manager()
```