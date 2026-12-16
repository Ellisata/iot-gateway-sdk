// SPDX-License-Identifier: Apache-2.0
// Copyright (c) 2026 Edwin and iot-gateway contributors

package driver

// 本文件是「表单辅助：从设备读取可订阅条目列表」的**协议无关契约**。
//
// 与 discovery.go / pointDiscovery.go 的关系：三者都是设备扫描能力，但支点不同 ——
//
//	discovery.go      扫**网络**：目标是一个 IP:端口，回答"这是不是我的设备"。
//	pointDiscovery.go 扫**设备点位**：目标是一台已存在的设备，返回可建点位的地址清单。
//	本文件             读**设备条目**：目标是一份尚未保存的连接配置（表单里刚填的），
//	                 插件连过去列出现有 topic / 条目，供前端回填表单字段。
//
// 它**不是扫描任务**：没有会话、没有部分结果、没有复用串口的需求 —— 只是一次
// 请求-应答的元数据查询，结果要么完整拿到、要么报错。
//
// 真名用 「TopicList」 而不是 「TopicDiscovery」：Discovery/PointDiscovery 的语义
// 是带任务与预算的分批扫描，复用 "Discovery" 会模糊两者的边界。本能力当前由
// ROS 2（/rosapi/topics）实现，将来其它有"可枚举条目"概念的协议也可以声明它。
//
// 与另两项能力共享的三条道理：能力声明在 Meta 里是可选指针（nil = 不支持，
// 不递增 APIVersion）；预算由插件声明 `MaxBudgetMs`，网关 RPC 超时按它推导；
// 网关侧的能力表每次现算、不建缓存（热升级只替换 Meta）。

// TopicListSpec 插件为某个协议声明的「读取条目列表」能力。
//
// 在 driversdk.Meta 的 Protocol 里以指针出现：**nil 表示该协议不支持**。
// 声明了它就必须在 driversdk.Capabilities.TopicListers 里给出对应实现，
// 否则插件启动即失败（与 Discovery / PointDiscovery 同一条校验）。
//
// 可选字段 ⇒ 不递增 APIVersion：新网关 + 旧插件走 nil 分支（不显示按钮），
// 旧网关 + 新插件忽略未知字段。
//
// 与 Discovery 不同，**串口协议允许声明它**：本能力不依赖 host/port 的目标模型，
// 输入是协议自己的连接配置（由插件决定读哪些字段）。
type TopicListSpec struct {
	// Title 按钮/入口的显示名，如「从设备读取 topic 列表」。
	Title string `json:"title"`

	// Description 该协议读取条目列表的行为说明，展示给用户（如"会列出当前 ROS 图
	// 里的全部 topic，包含图像/点云等大消息，请按需删减"）。**这段文案是用户
	// 理解结果性质的主要来源**，插件作者应写清楚自己这个协议的局限。
	Description string `json:"description,omitempty"`

	// TitleI18n / DescriptionI18n 可选的按语言覆盖文案，键与 form-create 的
	// options.language 一致（`zh-cn` / `en`）。缺省语言回退 Title / Description，
	// 因此只需填非源语言（源语言是中文，通常只填 en）。
	//
	// 与 FormJSON 一样是**可选字段**，引入不递增 APIVersion。
	TitleI18n       map[string]string `json:"titleI18n,omitempty"`
	DescriptionI18n map[string]string `json:"descriptionI18n,omitempty"`

	// MaxBudgetMs 插件自报的本次查询硬预算（毫秒）。像另两项能力一样，它不是
	// "期望值"而是"承诺"：lister 必须在它之内返回，网关侧的 RPC 超时按它推导。
	//
	// 网关侧还会把它钳到一个更小的上限（同步 HTTP 链路，见 pluginhost 的
	// topicListGatewayBudgetCapMs）。
	MaxBudgetMs int `json:"maxBudgetMs"`
}

// ProtocolTopicList 协议 → 条目列表能力的绑定，供网关列举支持该能力的协议。
type ProtocolTopicList struct {
	// Protocol 协议名（= Meta.Protocols[].Name = iot_protocol.name）。
	Protocol string `json:"protocol"`

	// Spec 该协议声明的能力规格。
	Spec TopicListSpec `json:"spec"`
}

// TopicInfo 设备上存在的一个可订阅条目（ROS 2 的 topic）。
type TopicInfo struct {
	// Name 条目名，如 /joint_states。
	Name string `json:"name"`

	// Type 消息类型，如 sensor_msgs/msg/JointState。**允许为空**：rosapi 的
	// types 数组在部分版本上缺失或与 topics 错位，而订阅端可自行推断类型。
	Type string `json:"type,omitempty"`
}

// TopicListResult 一次条目列表查询的结果。
//
// **没有部分结果与截断标志**：底层是一次元数据查询（如 /rosapi/topics），要么
// 完整返回当前列表、要么失败。空列表是正常成功（设备上当前没有条目）。
type TopicListResult struct {
	// Topics 设备当前存在的条目列表。必须是非 nil 切片（空结果序列化为 []）。
	Topics []TopicInfo `json:"topics"`

	// ElapsedMs 本次查询耗时（毫秒），仅用于诊断与界面提示。
	ElapsedMs int `json:"elapsedMs,omitempty"`
}
