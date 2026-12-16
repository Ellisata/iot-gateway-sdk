// SPDX-License-Identifier: Apache-2.0
// Copyright (c) 2026 Edwin and iot-gateway contributors

package driversdk

import "github.com/Ellisata/iot-gateway-sdk/driver"

// 本文件是驱动插件方法（connect/read/isConnected/close/ping）的参数与结果
// 结构。信封与帧编解码在 github.com/Ellisata/iot-gateway-sdk/pluginwire，插件作者无需关心。
// 网关侧的宿主不在本 SDK 内，但它与插件共用同一份线协议定义，以保证两侧不会各自漂移。

// ConnectParams connect 请求参数。
//
// 不带 session：会话 id 由插件进程分配并在应答中返回。这样网关侧的
// remoteDriver 永远只持有"插件最后告诉它的 id"，进程重启后不可能用陈旧 id
// 误打到新进程的其它会话上。
type ConnectParams struct {
	// Protocol 目标协议名（Meta.Protocols 中的一项）。
	// 一个插件可能提供多个协议，子进程据此选择对应的工厂。
	Protocol string `json:"protocol"`

	ProtocolJSON string `json:"protocolJson"`

	// SerialProxy 由网关置位：本次会话的串口必须经宿主代理（serial.* RPC），
	// 不得在本进程内打开端口。只有「同端口上全部协议都声明了 SerialProxy」
	// 时网关才会置位；旧网关从不置位，插件保持直连（见 Meta.Protocols）。
	SerialProxy bool `json:"serialProxy,omitempty"`
}

// ConnectResult connect 应答。
type ConnectResult struct {
	// Session 本次连接在插件进程内的会话 id（0 保留为"未分配"）。
	Session uint64 `json:"session"`

	// Connected Connect 返回 nil 后驱动的实际连接状态。
	Connected bool `json:"connected"`
}

// WireAddr 是 driver.DeviceAddress 在 RPC 层的投影：只含驱动 Read 真正读取的字段。
//
// Label/Description/CommonDataType/ScanFrequency 等由网关侧保留
// （采集引擎的 toRecords 直接取 addrs[i]），不过线——2000 点位/批时
// 这些字段占了大半 JSON 体积。
//
// ByteOrderLayout 是点位级字节/字排列布局（空串 = 跟随设备配置）。它**必须**过线：
// 解码发生在插件进程里，网关侧没有解码函数。注意 ReadParams 走位置式二进制载荷
// （见 binary.go），因此加字段是**不向后兼容**的线协议变更，由 Meta.APIVersion 把关。
type WireAddr struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	DataType string `json:"dataType"`

	// ByteOrderLayout 点位级布局；空串表示跟随设备配置。
	ByteOrderLayout string `json:"byteOrderLayout,omitempty"`
}

// ReadParams read 请求参数。
type ReadParams struct {
	Session uint64     `json:"session"`
	Addrs   []WireAddr `json:"addrs"`
}

// ReadReply read 应答。
//
// Connected 在**成功与驱动报错两种情况下都必须填**：链路掉线时驱动返回
// error 且 IsConnected()==false，网关据此在下一轮轮询触发重连
// （采集引擎只在 IsConnected()==false 时重连，Read 报错本身不触发）。
type ReadReply struct {
	Results   []driver.ReadResult `json:"results"`
	Connected bool                `json:"connected"`
}

// WriteParams write 请求参数。
//
// 与 read 的 WireAddr 不同，这里直接复用 driver.WriteRequest：写是冷路径
// （一次控制下发几个点），没有省字段的必要，且请求/应答的结构在 SDK 里
// 只有一份，避免两套定义漂移。载荷保持 JSON 编码（见 pluginwire.MethodWrite）。
type WriteParams struct {
	Session uint64                `json:"session"`
	Writes  []driver.WriteRequest `json:"writes"`
}

// WriteReply write 应答。
//
// Connected 与 ReadReply 同义：**成功与驱动报错两种情况下都必须填**。
// 写入遇到链路错误时驱动返回 error 且 IsConnected()==false，网关据此在
// 下一轮轮询触发重连。
type WriteReply struct {
	Results   []driver.WriteResult `json:"results"`
	Connected bool                 `json:"connected"`
}

// StreamOpenParams 开始事件推送。
//
// Addrs 只在 open 时过线一次：流生命周期内点位集合不变，后续 next 只带会话。
// 与 read 一样，网关只投影驱动真正读取的字段（见 WireAddr）。
type StreamOpenParams struct {
	Session uint64     `json:"session"`
	Addrs   []WireAddr `json:"addrs"`
}

// StreamNextParams 拉取下一批事件。
//
// WaitMS 是插件侧的最长等待时间：没有事件时到点回一个空批次，使网关的
// 长轮询能周期性地检查取消与进程状态，而不是无限挂起。
type StreamNextParams struct {
	Session uint64 `json:"session"`
	WaitMS  int    `json:"waitMs"`
}

// StreamReply 一批事件。
//
// Closed=true 表示驱动的 Stream channel 已关闭（ctx 取消或链路断开），
// 网关据此结束长轮询并回落到周期轮询。与 read 一样走位置式二进制载荷。
type StreamReply struct {
	Results []driver.ReadResult `json:"results"`
	Closed  bool                `json:"closed,omitempty"`
}

// ActionSendParams action.send 请求参数。
//
// 与 write 一样**带会话**：动作必须复用正在采集的那条连接（串口独占、
// 厂商 SDK 单连接都要求如此）。
type ActionSendParams struct {
	Session uint64               `json:"session"`
	Request driver.ActionRequest `json:"request"`
}

// ActionSendReply action.send 应答。
//
// Connected 与 ReadReply/WriteReply 同义：**成功与驱动报错两种情况下都必须填**。
type ActionSendReply struct {
	Handle    driver.ActionHandle `json:"handle"`
	Connected bool                `json:"connected"`
}

// ActionCancelParams action.cancel 请求参数。
type ActionCancelParams struct {
	Session uint64           `json:"session"`
	Ref     driver.ActionRef `json:"ref"`
}

// ActionCancelReply action.cancel 应答。
type ActionCancelReply struct {
	Connected bool `json:"connected"`
}

// ActionStatusParams action.status 请求参数。
//
// 一次可以查询多个 goal：网关侧任务引擎按设备聚合后在一次 RPC 里取齐，
// 避免每个任务一次往返。
type ActionStatusParams struct {
	Session uint64             `json:"session"`
	Refs    []driver.ActionRef `json:"refs"`
}

// ActionStatusReply action.status 应答。
//
// Statuses 必须与 Refs 等长且同序；不认识的 goal 由驱动填 State=UNKNOWN。
type ActionStatusReply struct {
	Statuses  []driver.ActionStatus `json:"statuses"`
	Connected bool                  `json:"connected"`
}

// SessionParams 只需 session 的方法（isConnected / close / stream.close）的参数。
type SessionParams struct {
	Session uint64 `json:"session"`
}

// IsConnectedReply isConnected 应答。
type IsConnectedReply struct {
	Connected bool `json:"connected"`
}

// PingParams ping 请求参数。
//
// ping **不带 session**：driver.PingDevice 从不调用 Close，若 ping 分配了会话
// 资源则每次「测试连接」泄漏一个。但这不等于必须用临时实例 —— 插件侧会先看看
// 有没有同协议的活跃会话可以复用（串口独占，见 serve.go 的 pingViaSession），
// 复用不分配任何新资源。
type PingParams struct {
	// Protocol 目标协议名（Meta.Protocols 中的一项）。
	Protocol string `json:"protocol"`

	ProtocolJSON string `json:"protocolJson"`

	// SerialProxy 同 ConnectParams.SerialProxy：网关侧的这条临时实例/复用的
	// 会话是否走宿主代理。复用命中时以既有会话的配置为准。
	SerialProxy bool `json:"serialProxy,omitempty"`
}

// CloseReply 关闭会话的应答，含关闭后的连接状态。
type CloseReply struct {
	Connected bool `json:"connected"`
}

// ProbeParams probe（局域网扫描发现）请求参数。
//
// 与 ping 一样**不带 session**：探测不分配会话、不持有跨调用资源，
// 调用方（devicescan 引擎）也永远不会为它调 Close —— 理由与 PingParams 完全一致，
// 若 probe 分配了会话资源则每次扫描都会泄漏一个。
//
// **一次 RPC 只带一个目标**（不是一批）：契约最简单，插件不必自己写并发与
// 批量预算分摊，吞吐由网关侧的 worker 池控制。代价是 /24 网段会产生 254 次
// RPC —— 对本地管道而言可忽略，而"每目标一次超时"的卡死计数风险由
// pluginhost/client.go 里「取消不计入超时」那条规则消除。
//
// 本类型**刻意只走 JSON**（不实现 pluginwire.BinaryEncoder）：probe 是冷路径，
// 一次扫描最多几百次调用，二进制编码省不下任何可感知的东西，而"意外实现
// BinaryEncoder 导致静默换编码"是 pluginwire 注释里警示过的失败模式。
// driversdk/rpc_test.go 的 TestProbeParamsStayJSON 钉住这一点。
type ProbeParams struct {
	// Protocol 目标协议名（Meta.Protocols 中的一项）。
	Protocol string `json:"protocol"`

	// Options 扫描选项，形状由该协议 DiscoverySpec.FormJSON 定义，原样透给 prober。
	//
	// **用 string 而不是 json.RawMessage**：空的 RawMessage 会让网关侧
	// EncodeBody 的 json.Marshal 校验失败，报出来是一句指向"编码失败"的错，
	// 与真正的根因（用户没填扫描选项）相隔十万八千里。ConnectParams.ProtocolJSON
	// 已是同一个先例。
	Options string `json:"options,omitempty"`

	// Target 本次要探测的单个目标。
	Target driver.ScanTarget `json:"target"`

	// BudgetMs 网关希望本次探测占用的时间上限（毫秒）。插件实际采用的预算取
	// **自己声明的 MaxBudgetMs 与该值的较小者** —— 插件是必须不超时的那一方，
	// 不能把这条不变量交给对端给的值。
	BudgetMs int `json:"budgetMs,omitempty"`
}

// ProbeTargetError 单个目标的探测失败。
//
// **"没扫到"不是错误**，不进这里：目标上跑着别的服务、或者压根没有设备，
// 都是扫描的正常结果（prober 返回空列表 + nil error）。这里只装探测本身
// 失败了的情形（选项解析失败、协议内部错误），以便前端能把原因显示给用户。
type ProbeTargetError struct {
	Host   string `json:"host"`
	Reason string `json:"reason"`
}

// ProbeReply probe 应答。
//
// 一个目标可能产出多台设备：广播探测下多台设备同时应答，单播探测下
// 同一 IP 的多个站号也可能各算一台。
type ProbeReply struct {
	Devices []driver.DiscoveredDevice `json:"devices"`
	Errors  []ProbeTargetError        `json:"errors,omitempty"`
}

// DiscoverPointsParams 点位范围扫描的请求参数。
//
// 与 probe 的区别是**要复用会话**：probe 问的是"这个 IP 上有没有设备"（本机无涉），
// 而点位扫描问的是"这台**已存在的设备**上有哪些点位" —— 它必须读那台设备，
// 而在独占串口的场景下，唯一能读的就是正在采集的那个会话
// （见 driversdk 的 FindPointsRequest.Session 与 serve.go 的回退规则）。
//
// 与 PingParams 一样不带 session 字段：复用哪条连接由插件侧决定，网关侧不持有会话。
//
// 本类型**刻意只走 JSON**（不实现 pluginwire.BinaryEncoder），理由同 ProbeParams。
type DiscoverPointsParams struct {
	// Protocol 目标协议名（Meta.Protocols 中的一项）。
	Protocol string `json:"protocol"`

	// ProtocolJSON 该设备的连接配置。**由网关从 device 行读取后透传**，
	// 不接受客户端的值 —— 它决定网关去连哪台设备。
	ProtocolJSON string `json:"protocolJson"`

	// SerialProxy 同 ConnectParams.SerialProxy：临时实例也必须走宿主代理，
	// 否则会与采集会话抢同一个物理口的第二个 fd。
	SerialProxy bool `json:"serialProxy,omitempty"`

	// Options 扫描选项，形状由该协议 PointDiscoverySpec.FormJSON 定义，原样透给 finder。
	// 用 string 而非 json.RawMessage 的理由同 ProbeParams.Options。
	Options string `json:"options,omitempty"`

	// BudgetMs 网关希望本次扫描占用的时间上限（毫秒）。插件实际采用的预算取
	// **自己声明的 MaxBudgetMs 与该值的较小者**。
	//
	// 网关还会把这个值再钳到一个更小的上限（pluginhost 的
	// pointScanGatewayBudgetCapMs），因为这条链路是同步 HTTP ——
	// 详见 specs/point-discovery.md §4。
	BudgetMs int `json:"budgetMs,omitempty"`
}

// DiscoverPointsReply 点位扫描的应答。直接复用契约类型，不另包一层 ——
// 与 discover/probe 的取舍一致（那边也只有 Devices/Errors，包装只会多一层解引用）。
type DiscoverPointsReply = driver.PointScanResult

// ListTopicsParams listTopics（条目列表查询）请求参数。
//
// 与 probe 一样**不带 session**：这不是扫描任务，不分配会话、不持有跨调用资源，
// 调用方永远不会为它调 Close。与 discoverPoints 也不同 —— 后者复用已存在设备的
// 采集会话，而 listTopics 面向**尚未保存**的表单配置，只读连接相关字段。
//
// 本类型**刻意只走 JSON**（不实现 pluginwire.BinaryEncoder）：理由同 ProbeParams，
// driversdk/topiclist_test.go 的 TestListTopicsParamsStayJSON 钉住这一点。
type ListTopicsParams struct {
	// Protocol 目标协议名（Meta.Protocols 中的一项）。
	Protocol string `json:"protocol"`

	// ProtocolJSON 表单当前的协议配置（尚未保存，可能不完整）。
	//
	// **实现只能读取连接相关字段，不得要求整份配置通过 ParseConfig**：调用方
	// 点按钮的场景恰恰可能是 topics 文本框还空着或写坏了。读不到连接字段时
	// 返回明确的错误（由网关展示给用户），而不是零值静默。
	ProtocolJSON string `json:"protocolJson"`

	// BudgetMs 网关希望本次查询占用的时间上限（毫秒）。插件实际采用的预算取
	// **自己声明的 MaxBudgetMs 与该值的较小者**；<= 0 视为未指定，用声明值。
	BudgetMs int `json:"budgetMs,omitempty"`
}

// ListTopicsReply 条目列表查询的应答。直接复用契约类型，与 DiscoverPointsReply 同取舍。
type ListTopicsReply = driver.TopicListResult
