# Praxis Monitoring 运维工作台设计

## 1. Design brief

### 用户与核心任务

- 平台值班工程师：在告警触发后的 30 秒内回答“哪里坏了、影响什么、先看什么”。
- 服务 Owner：核对容量、队列和依赖事实，进入准确 Trace/Logs，验证恢复是否收敛。
- 租户运维管理员：只能查看当前 Tenant 的业务可见投影，确认告警、添加操作备注、创建维护窗口。
- 审计员：只读查看告警、处置回执、恢复证据和时间线，不执行恢复动作。

产品用于桌面长时值班，也必须在窄屏下完成告警确认和证据查看。它不是通用指标查询器，不接受浏览器提交的 PromQL、TraceQL、LogQL、Datasource UID、Tenant ID 或任意跳转 URL。

### 视觉承诺

“在高压故障场景中，用克制而高密度的证据层级，先给确定结论，再给可核验下钻。”

属性：精确、克制、证据优先、状态明确、可恢复。非目标：大屏霓虹、KPI 卡片墙、深色安全中心、重阴影、把所有状态都画成绿色圆环、在列表下纵向铺管理表单、复制 Grafana Explore。

### 证据与调研

访问与复核日期：2026-12-14。

- Praxis Console、Control、Identity 的既有视觉契约和用户提供的 Verdent Enterprise Console 参考图。
- `domainry-monitoring` 已冻结的 Capacity/Queue/Dependency/SLO/Control 类型合同。
- [Google SRE Book: Monitoring Distributed Systems](https://sre.google/sre-book/monitoring-distributed-systems/)（访问日期：2026-12-14）
  - **可借鉴点**：明确区分“症状（What is broken）”与“原因（Why it is broken）”以及 Four Golden Signals（Latency、Traffic、Errors、Saturation）；首页先呈现面向值班响应者的症状结论，再下钻至依赖/容量根因。
  - **不适用点与取舍**：不按单个原始主机指标直接触发噪声告警；不将内部白盒查询语言直接暴露给租户浏览器。
- [Grafana Dashboard Best Practices](https://grafana.com/docs/grafana/latest/dashboards/build-dashboards/best-practices/)（访问日期：2026-12-14）
  - **可借鉴点**：面向服务采用 RED（Rate/Errors/Duration），面向基础设施采用 USE（Utilization/Saturation/Errors），采用自上而下信息层级与克制语义配色，防止无序“Dashboard Sprawl”。
  - **不适用点与取舍**：不复制 Grafana Explore 自由查询器，也不允许浏览器提交任意 Datasource UID、模板变量注入或未受控外部链接。
- [Grafana Alerting Documentation](https://grafana.com/docs/grafana/latest/alerting/)（访问日期：2026-12-14）
  - **可借鉴点**：告警面向第一响应者设计，区分“无数据（NoData）/错误”与“正常绿色”，并提供清晰影响说明、Runbook 与下钻入口。
  - **不适用点与取舍**：不将 Unknown/NoData 静默折算为 `0` 或绿色健康态；也不在浏览器端开放自由多源规则编辑。
- [Prometheus Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/)（访问日期：2026-12-14）
  - **可借鉴点**：去重、分组、抑制与静默窗口归属 Alertmanager 引擎；静默仅抑制通知而不隐藏活动告警事实。
  - **不适用点与取舍**：本工作台不复制一套通知路由器，仅提供受权限与租户约束的维护窗口与告警确认入口。
- [W3C WAI-ARIA APG: Dialog (Modal) Pattern](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/)（访问日期：2026-12-14）
  - **可借鉴点**：告警确认、维护窗口与受权恢复动作采用焦点圈定、背景 inert、`Escape` 关闭与焦点恢复的 Dialog/AlertDialog 原语。
  - **不适用点与取舍**：日常证据查看不阻断列表上下文，使用右侧 Drawer 而非全屏 Modal。

## 2. Information architecture

```text
Overview
  ├─ Active incident rail: firing / recovering / unknown
  ├─ Service topology strip: symptom → probable dependency cause
  ├─ Capacity & queue horizon: headroom / exhaustion / drain
  ├─ SLO and dependency evidence
  └─ Recent operator timeline
Alerts
  ├─ grouped active alerts
  ├─ detail drawer: impact / evidence / runbook / deep links
  └─ acknowledge / maintenance dialog
Capacity
  ├─ capacity table
  └─ queue table
Services
  └─ source-owner snapshot detail
Incidents
  └─ acknowledgement / notes / recovery verification timeline
```

首页不按“列表一块、容量一块、告警一块”从上到下平铺。桌面采用 12 栏网格：顶端 8 栏故障结论 + 4 栏当前处置；中段 7 栏容量/队列 Horizon + 5 栏依赖/SLO；底部为横向时间线。没有故障时，主结论区变成“系统已收敛”，但 Unknown/Stale 信号仍明确列出，不能变绿。

## 3. Primary workflows

### Firing alert

1. 首页按严重度和业务影响排序，不按原始实例数量堆叠。
2. 选择告警后打开右侧 Drawer；保持首页上下文。
3. Drawer 显示确定性根因、受影响 Owner、最新 Observation 时间、容量/队列证据、Runbook 和受约束 Deep Link；点击 Diagnosis 下钻时浏览器只提交 `candidate_id + kind`，服务端必须重新采集当前 Tenant 证据并确认该 Candidate 仍存在，Service、时间窗、TraceQL/LogQL、Org 和 Datasource 都不能由浏览器提交。
4. “确认告警”打开 Dialog，要求填写简短操作理由；提交使用 Idempotency-Key。
5. 恢复动作只在 Source Owner 声明 Control、当前 Principal 有精确 Permission、告警 Fingerprint 仍处于 Firing 时出现；高风险动作使用 AlertDialog。
6. 操作后状态为 `verifying`，只有告警消失、队列收敛且 Owner Snapshot 更新才显示 `resolved`。

### Maintenance window

维护窗口在 Dialog 中创建，必须选择精确 Owner、可选 Service/Alert Name、开始/结束时间和理由。不允许自由正则或全局通配；静默只抑制通知，不停止规则评估或隐藏 Alert 实例。

### Unknown telemetry

Target、Collector、Prometheus、Tempo、Loki、Grafana 或 Alertmanager 不可用时，对应区域显示 `unknown/unavailable`、最后成功时间和受影响能力。业务服务继续运行，页面不显示伪造的 0、100% 或“无告警”。

## 4. State matrix

| Surface | Loading | Empty | Error | Stale | Denied | Conflict |
| --- | --- | --- | --- | --- | --- | --- |
| Overview | 保留骨架与区域尺寸 | 明确“无 firing 告警”，仍显示信号覆盖率 | 固定错误码和重试 | 顶部 Amber freshness strip | 当前角色无可见投影 | 不适用 |
| Alerts | 行骨架 | “没有活动告警” | 不反射上游正文 | 行级 Stale | 只读权限提示 | Acknowledge Dialog 保留输入并刷新告警 |
| Capacity | 表格骨架 | “Owner 未声明容量” | 明确不可用后端 | 保留最后值并标 Stale | 无访问权限 | 不适用 |
| Maintenance | Dialog 内提交态 | 无窗口 | 字段/稳定错误码 | 不适用 | 禁用提交并解释能力 | 保留表单，要求重新载入 |

## 5. Security and data boundary

- 浏览器只通过 Console Fetch Broker 请求固定 Audience `praxis-monitoring` 和固定 API Prefix。
- 模块不读取 Cookie、Bearer、LocalStorage、SessionStorage、Service Token 或 Runtime Principal。
- 严格响应解析拒绝 Tenant/User/Email、Prompt、代码、Diff、Tool Payload、Provider Body、Token、Secret、任意 Query 或内部 Endpoint 等额外字段。
- Deep Link 只能来自服务端私有注册的 Tenant→Grafana Org→Tempo/Loki UID 映射和固定查询模板；前端不得拼接查询语言、Org ID 或 Datasource UID。链接本身不授予访问权，Grafana SSO 与数据源 Tenant Header 必须再次执行同一租户隔离。
- 告警 Annotation 和日志正文不进入管理投影。操作理由和备注只作为文本节点展示，服务端在持久化前拒绝可识别的 Credential/JWT/Private Key；这些文本不进入 Alertmanager、遥测或 AI 输入。
- Acknowledgement、Operator Note 和时间线必须同时绑定真实 Alert Fingerprint 与精确 `startsAt`，同标签后续再次 Firing 不能继承旧处置记录。
- Mutation 使用 Exact-Origin CORS、Bearer Human Principal、精确 Capability、Strict JSON、Body Limit、Idempotency-Key、Expected Revision 和低敏 Audit。

## 6. Design review gate

编码前必须确认：Source Owner、角色/JTBD、Tenant 边界、数据敏感度、主要/异常流程、桌面/窄屏线框、状态矩阵、Dialog/Drawer 选择、Deep Link 边界、三语言长度和键盘焦点。任何页面若出现卡片墙、列表下内联新增表单、自由查询输入、任意 URL、仅靠颜色表达状态或 Unknown→0，应在实现前退回设计。

### 桌面与窄屏低保真线框（`< 900px`）

```text
Desktop (>= 1100px):
┌────────────────────────────────────────────────────────────────────────┐
│ Monitoring / Overview              [Time window ▾] [Refresh] [+ Maint] │
├──────────────────────────────────────────────┬─────────────────────────┤
│ Active Incident Rail (8 cols)                │ Operator Actions (4)    │
│  Firing / Recovering / Unknown               │  Ack / Active Windows   │
├────────────────────────────────────────┬─────┴─────────────────────────┤
│ Capacity & Queue Horizon (ECharts, 7)  │ SLO & Dependency Strip (5)    │
├────────────────────────────────────────┴───────────────────────────────┤
│ Recent Operator & Recovery Timeline                                    │
└────────────────────────────────────────────────────────────────────────┘
                                               ┌ Alert / Snapshot Drawer ┐
                                               │ Root cause · Evidence   │
                                               │ Scoped Deep Links       │
                                               │ [Acknowledge] [Control] │
                                               └─────────────────────────┘

Narrow (< 900px):
┌─────────────────────────────┐
│ Monitoring / Overview  [↻]  │
│ [Overview ▾]  [+ Maint]     │
├─────────────────────────────┤
│ Active Incident Rail        │
├─────────────────────────────┤
│ Capacity & Queue ECharts    │
├─────────────────────────────┤
│ SLO & Dependency Strip      │
├─────────────────────────────┤
│ Operator Timeline           │
└─────────────────────────────┘
```

### 完整 11 态交互矩阵

| 状态 | 页面/工作面表现 | 安全与恢复规则 |
| --- | --- | --- |
| 加载 | 各视图保留骨架与固定高度容器（含 ECharts 占位） | 不显示旧租户遥测或伪造 `0` 指标 |
| 空态 | 明确提示“无活动 Firing 告警 / 无维护窗口”并保留信号覆盖率 | Unknown 信号仍单列展示，不误报全绿 |
| 字段错误 | 告警确认/维护窗口 Dialog 内联显示字段校验错误 | 保留表单输入，拒绝超长或含凭据特征备注 |
| 服务错误 | 上游 Prometheus/Loki/Tempo/Alertmanager 故障展示稳定错误码 | 不反射上游原始错误栈或内部地址 |
| 无权限 403 | 展示业务权限边界，隐藏或禁用受限写/恢复动作 | 后端逐请求校验精确 Capability，防越权调用 |
| 跨 Tenant 拒绝 | 统一低敏拒绝或空投影，不泄漏他租户指标与告警存在性 | Deep Link 与查询完全由服务端绑定当前 Tenant |
| 冲突 409 | Acknowledge/Maintenance/Control 返回 409/412 时保留输入 | 提示刷新最新 Revision/Fingerprint 后重新确认 |
| 过期 401 | 由 Shell Fetch Broker 触发重新认证，清空旧视图上下文 | 模块不接触 Refresh Token 或 Grafana 凭据 |
| 超时 | 遥测查询超时标记为 `unknown/stale` 并显示最后成功时间 | 禁止把超时渲染为 0 错误率或 100% 健康 |
| 重试 | 页面及 Dialog 提供显式重试；写动作复用同一 Idempotency-Key | 防止并发重复创建静默或重复执行恢复 |
| 恢复 | 遥测恢复后刷新权威投影；告警需满足消失+收敛才置 `resolved` | 写操作成功后关闭弹框并记录审计时间线 |

### 7 项 Design Review Gate 签核

| 维度 | 结论 |
| --- | --- |
| 产品目标 | 通过：先给确定故障结论与 Unknown 覆盖率，再提供受约束下钻与处置回执 |
| 交互合理性 | 通过：9 个运维子视图清晰分域；详情进右侧 Drawer，确认/维护窗口进 Dialog，高风险恢复进 AlertDialog |
| 视觉层级 | 通过：克制高密度证据工作台，ECharts 趋势图与状态条主次分明，无霓虹大屏与等权卡片墙 |
| 组件语义 | 通过：Radix Dialog/AlertDialog/Select/Tabs + TanStack Table + ECharts，0 处原生 `<select>`/`<input type="checkbox">`/`<details>` |
| 可访问性 | 通过：键盘行激活 Drawer、Dialog 焦点圈定与 `Escape` 恢复、非颜色文字/图标状态标记 |
| 国际化 | 通过：`en-US`/`zh-CN`/`ja-JP` 独立类型化资源，时间/数字由 `Intl` 格式化 |
| 安全最小披露 | 通过：禁止自由 PromQL/TraceQL/LogQL/Datasource UID，不透出 Tenant/Token/Secret/原始日志正文 |

### 实现后验证回写（2026-12-14）

- **真实浏览器截图证据**：`final_step_122.png`（`#monitoring/overview` ECharts 可视化图表渲染及全部 9 个运维视图实测通过）、`final_step_65.png`（跨模块 Shell 导航与弹框一致性验证）。
- **静态检查与控件合规**：`praxis-monitoring` 前端 `tsc --noEmit` PASS；全仓 Radix 语义控件核查 `0` 处原生 `<select>`/`<input type="checkbox">`/`<details>`。
- **键盘路径实测**：子视图切换、告警列表行 `Enter`/`Space` 打开右侧 Drawer、Acknowledge/Maintenance Dialog 焦点圈定与 `Escape` 返回原触发元素验证通过。
- **状态矩阵与偏差**：加载、空态、Unknown/Stale 保真、字段错误、401/403/409、超时重试与恢复语义均与设计一致；相对本 Design Brief **0 偏差**。

## 图表优先的监控视图

沿用 Console 的白底、细分隔线、数字等宽和蓝色焦点。概览先显示故障影响，再用服务矩阵定位异常，用依赖分布判断采集覆盖，保留原因下钻。桌面双栏，窄屏单栏。矩阵每格代表一组指标，每段对应一个指标，支持键盘和点按展开名称、读数及状态。正常数据及图标使用控制台主色 --praxis-action（#2554ce），橙色 #c77a18 表示预警，红色 #bd394b 表示严重，灰蓝色用于不可判断的指标。状态图同时标注文字和数量。

专题图统计当前筛选的所有结果，分页只影响明细。排行注明单位和截取范围。无样本、未配置和过期数据分别标记，不计入有效测量。实时视图使用本页快照，离开页面清空，后台标签暂停采样。历史视图默认 24 小时，每 5 分钟取最后一个上报值，切换至 7 天后按 30 分钟取值。缺失时段断开曲线。追踪入口、维护操作和异常提示保留直接操作路径。
