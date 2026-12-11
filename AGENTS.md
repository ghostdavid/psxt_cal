# S参数串扰功率和计算 for Cadence Sigrity

## 概况与交付

Windows x64 的 Go + MyGo 原生桌面工具。选择一个 Touchstone 网络，在外部 Cadence GUI 中按所选攻击列生成远端、近端功率和曲线；两列均选择时再生成总串扰曲线。交付形态为独立单 EXE；版本和产品信息以 `mygo.json` 为准。源文件不改写，结果留在 Cadence 的活动视图中。

## 规则与限制

- `S1[响应,激励]` 必须是所加载文件的单端矩阵。仅按矩阵一基位置计算，不取注释名里的工程编号，不从物理名推断正负极。对脚本选项、许可证、GUI 消息循环及表达式兼容性的判断以目标 Cadence 版本为准。
- 只向本工具打开的会话发送固定类型任务，不接管已有进程、不隐藏窗口、不自动退出。不能把启动、已接收、单次调用返回或连接断开当作任务完成。不得使用替身 EXE 作联调。
- 只读识别 Touchstone 抬头和第一项网络频率；不宣称检验过完整频点或完整矩阵。命令中的路径和表达式为数据，不拼入 Python 源码。

## 设计与决策

1. 端口映射保留完整注释：Cadence 取主表行序，Ansys 按编号映射，未提供名称时显示位置编号。区分矩阵元标签、主表、辅助表和差分引用；已知计数冲突时停止。
2. 每次加载新建可见的 Cadence 会话以隔离 `S1`。首次调用原子释放按内容寻址的固定 `-py` 入口；验证缓存后锁定并交给 Cadence。认证的本机连接只传递已固定摘要的业务代码和独立任务帧。与 `snp_ports_modify` 的加载入口一致，固定 `-py` 脚本直接接收首个加载任务，`import curvedb` 后依次同步调用 `load_curve_files`、`find_network`、`select_matrix_element`、`get_view_manager`、`display_all_curves(False, {'Network': path})`。加载进度单向回报，不等待 GUI 定时器或逐步日志确认；最后一条 API 返回后才报告完成。Go 将每次计算作为一份完整请求写入同一连接，写完即释放界面，只报告“计算命令已发送”。Cadence 收包线程只校验并按序排队，不调用 Cadence API；`-py` 脚本主线程依序执行曲线命令，并在每次 Cadence API 调用前后调用官方 `sigrity.yield_to_ui()` 处理窗口消息。计算不重新加载网络，不交换逐步 ACK 或完成回执；脚本输出保留调用前后状态，异常后继续处理下一个请求。连接中断不重发，也不关闭 Cadence。
3. Victim 限额、角色互斥和每列的有序勾选都由 Go 维护；Victim 必选，FEXT / NEXT 至少选择一列，差分时各列端口数为偶数并按勾选顺序组对，在表中标出对号 / 极性。每个攻击贡献并行准备，按原配对序合并；根号外统一 `/2`。仅为已选攻击列生成对应曲线，两列都非空时才生成 PSXT；按 PSFEXT、PSNEXT、PSXT 顺序逐条删除旧结果；有对应选择时紧接着创建该曲线，所有 API 调用串行执行。
4. 模式与端口选择同屏；状态日志和列表可拖动调高，设置仅驻内存。调用前取设置快照，所有 UI 状态回到窗口线程更新；每次加载有独立代号，不接收旧会话的状态更新。软件版本、第三方调用声明和许可全文共用同一「关于」只读区。

## 验证记录

- v1.0.5 用户实测 32 端口文件加载完成，单端 Victim 1、FEXT 18/19、NEXT 空时，点击计算后 Cadence 无响应。发送日志无法定位具体 API。v1.0.6 在接口模拟中用同一认证连接运行五个计算请求，核对了加载线程上的曲线调用顺序、单列和双列公式、空闲让出 UI、异常后继续下一请求和计算零回执。缺少 `yield_to_ui()` 时区分网络已加载与计算不可用。真实曲线和目标窗口响应待实测。
- v1.0.0 正式单 EXE 已做一次仅限界面的真实启动，并已关闭。两台显示器均为 2560×1440、100% 缩放；同一主窗口在 690×475、974×691、1390×880 三种客户区尺寸下，端口注释列和表格高度随窗口变化，主要控件未超出客户区。设置与关于弹窗可缩放，较小设置窗口的末尾说明需滚动查看。
- 该检查未确认手动拖动列宽、列表与日志分隔条的效果，也未验证不同 DPI 或系统文字缩放。未加载 S 参数、未计算、未启动 Cadence；不作为业务联调证据。

## 资料地图

```text
.
├── README.md / AGENTS.md       # 用户手册 / 项目约定
├── main.go / licenses.go      # 窗口入口与内嵌许可证
├── mygo.json / go.mod / go.sum # 产品信息与锁定的工具链依赖
├── build.bat / build.ps1      # Windows 构建入口及单文件交付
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
viewMgr.operate_expression({'NewCurveName' : 'PSXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(PSNEXT)^2+imag(PSNEXT)^2+real(PSFEXT)^2+imag(PSFEXT)^2)'})
```

以下假设差分模式下，Victim端口是1/2，FEXT端口是3/4 和5/6，NEXT端口是9/10 和11/12 情况下的命令
```
import curvedb
viewMgr = curvedb.get_view_manager()
curvedb.delete_curves({'Curve' : ['PSFEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSFEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+imag(S1[1,3]-S1[1,4]-S1[2,3]+S1[2,4])^2+real(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2+imag(S1[1,5]-S1[1,6]-S1[2,5]+S1[2,6])^2)/2'})
curvedb.delete_curves({'Curve' : ['PSNEXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSNEXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+imag(S1[1,9]-S1[1,10]-S1[2,9]+S1[2,10])^2+real(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2+imag(S1[1,11]-S1[1,12]-S1[2,11]+S1[2,12])^2)/2'})
curvedb.delete_curves({'Curve' : ['PSXT']})
viewMgr.operate_expression({'NewCurveName' : 'PSXT', 'CurveSet' : 'SZY', 'Source' : 'S', 'Expression' : 'Sqrt(real(PSNEXT)^2+imag(PSNEXT)^2+real(PSFEXT)^2+imag(PSFEXT)^2)'})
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