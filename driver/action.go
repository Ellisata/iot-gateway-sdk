// SPDX-License-Identifier: Apache-2.0
// Copyright (c) 2026 Edwin and iot-gateway contributors

package driver

// 长任务（Action / Goal）契约。
//
// 与 Writer、Streamer 一样是**可选能力**：driver.Driver 仍然只有五个方法，
// 需要"提交一个跨多轮执行、可查询进度、可取消的作业"的协议额外实现 Actioner，
// 并在 driversdk.Meta.Protocols[].Actions 里声明。引入不递增 APIVersion：
// 旧网关不声明就不会调用，旧插件不实现就不会被包装。
//
// 与 Writer 的分工：Writer 回答"把值写下去"（请求-应答，写入成功即结束）；
// Actioner 回答"提交一个作业"（接受只是开始，完成要看后续状态）。ROS 2 Action、
// 厂商 SDk 的长任务接口都属于后者。不要把长任务硬塞进 Writer：写成功只代表
// goal 被接受，会让调用方把"已接受"误当成"已完成"。

// Action 状态字符串。驱动的 ActionStatus.State 使用这些取值，网关侧任务引擎
// 据此映射终态。UNKNOWN 表示驱动不认识该 goal（例如插件重启后注册表丢失）。
const (
	ActionStateUnknown   = "UNKNOWN"
	ActionStateAccepted  = "ACCEPTED"
	ActionStateExecuting = "EXECUTING"
	ActionStateCanceling = "CANCELING"
	ActionStateSucceeded = "SUCCEEDED"
	ActionStateCanceled  = "CANCELED"
	ActionStateAborted   = "ABORTED"
	// ActionStateTimeout 驱动自己的结果超时（驱动配置的 resultTimeout，
	// 与网关任务超时相互独立）。任务引擎映射为 TIMEOUT。
	//
	// 它是**驱动本地观察**，不等于设备侧终态：驱动应继续接受该 goal 的后续
	// 状态更新，并允许用 GoalID 取消此时可能仍在执行的作业。
	ActionStateTimeout = "TIMEOUT"
)

// IsTerminalActionState 报告该状态是否可以让上层任务落终态。
//
// TIMEOUT 算在这里，但它只是**驱动本地观察**：设备侧作业可能仍在执行、
// 后续状态仍可能变化。需要判断“设备不会再变化”的驱动，应只看
// Succeeded / Canceled / Aborted。
func IsTerminalActionState(state string) bool {
	switch state {
	case ActionStateSucceeded, ActionStateCanceled, ActionStateAborted, ActionStateTimeout:
		return true
	default:
		return false
	}
}

// ActionRequest 提交一个动作。
//
// Name 是**驱动配置里的动作名**，不是协议原始地址：ROS 2 驱动里是配置的
// Action Server 名（如 /pick_place）；厂商驱动里是它自己的动作标识。网关不
// 认识协议的内部寻址，只按驱动声明过的名字提交。
type ActionRequest struct {
	// Name 动作名（必须与驱动配置中的一项一致）。
	Name string `json:"name"`
	// GoalJSON goal 消息的 JSON 对象。空串表示使用驱动的目标模板。
	//
	// 用字符串而不是结构化对象：goal 的字段形状由具体 Action 类型决定，
	// 网关只做透传；驱动在插件进程内按自己的类型解码，与 WriteRequest.Value
	// 同一个理由（类型信息不出插件进程）。
	GoalJSON string `json:"goalJson,omitempty"`
	// RequestID 调用方幂等键，可为空。驱动用它做日志关联，不要求实现幂等。
	RequestID string `json:"requestId,omitempty"`
}

// ActionHandle 一次成功提交的结果。
type ActionHandle struct {
	// Name 动作名，原样回传，便于调用方与请求对应。
	Name string `json:"name"`
	// GoalID 驱动/设备分配的 goal 标识。后续 CancelAction / ActionStatus
	// 都靠它定位这一个 goal，必须稳定且可跨 RPC 传递。
	//
	// SendAction 返回 error（提交是否到达设备未知）时，驱动只要已经生成
	// goal 标识就必须填这里。调用方据此仍可查询/取消，避免一次链路超时
	// 把可能已经在执行的作业变成孤儿；驱动应保留该标识至少到能给出确定
	// 状态（或超过自身保留期）为止。
	GoalID string `json:"goalId"`
	// Accepted 动作是否被设备接受。
	//
	// false 表示设备/服务端明确拒绝（参数不合法、同一动作已有进行中的 goal
	// 等），Message 给出原因。它与 error 的区别是**结果已知**：
	// error 表示链路失败、提交是否到达设备未知。
	Accepted bool `json:"accepted"`
	// Message 拒绝原因或补充说明（成功时为空）。
	Message string `json:"message,omitempty"`
	// UpdatedAtMS 接受时刻（Unix 毫秒）。0 表示驱动不提供。
	UpdatedAtMS int64 `json:"updatedAtMs,omitempty"`
}

// ActionRef 定位一个已提交的 goal。
//
// 同时带 Name 与 GoalID：GoalID 是驱动自己生成的，Name 让驱动不必维护全局
// UUID → action 的反向索引（ROS 2 驱动内部按 uuid 查表，Name 用于校验与日志）。
type ActionRef struct {
	Name   string `json:"name"`
	GoalID string `json:"goalId"`
}

// ActionStatus 一个 goal 的当前状态。
//
// 一次 ActionStatus 可以查询多个 ref，返回值必须与 refs **按索引一一对应**。
type ActionStatus struct {
	Name   string `json:"name"`
	GoalID string `json:"goalId"`
	// State ActionStateXxx 之一。驱动不认识该 goal 时填 UNKNOWN。
	State string `json:"state"`
	// FeedbackJSON 最新反馈的 JSON 对象（可为空）。用字符串的理由同
	// ActionRequest.GoalJSON。
	FeedbackJSON string `json:"feedbackJson,omitempty"`
	// ResultJSON 终态结果（可为空）。非终态时驱动可以不填。
	ResultJSON string `json:"resultJson,omitempty"`
	// ResultPending 终态已到达、但结果还在异步获取中。
	//
	// 驱动在自己的接收协程里看到终态后往往要另起一次 get_result 调用，
	// 这期间 ResultJSON 可能为空。置 true 让任务引擎继续轮询，不要把
	// "结果还没到"当成"结果为空"并立即落终态。老驱动不填（零值 false），
	// 行为与以前一致。
	ResultPending bool `json:"resultPending,omitempty"`
	// Message 错误/取消原因或补充说明。
	Message string `json:"message,omitempty"`
	// UpdatedAtMS 最近一次状态迁移时刻（Unix 毫秒）。0 表示驱动不提供。
	//
	// 网关侧任务引擎用它丢弃"任务开始之前"的旧状态，避免把上一个任务的
	// SUCCEEDED 当成本次结果。
	UpdatedAtMS int64 `json:"updatedAtMs,omitempty"`
}

// Actioner 由支持长任务/动作的驱动实现。
//
// 实现约束：
//   - 只在 Connect 成功之后调用；三个方法都必须自行串行化对底层连接的访问
//     （插件会话锁已提供一层，驱动内部的位读改写式操作仍需自己保证完整）。
//   - SendAction 只等待"接受/拒绝"，**不得阻塞到执行完成**。接受进
//     ActionHandle.Accepted，拒绝同时填 Message；只有链路/会话级失败才返回
//     error。返回 error 时调用方必须把这次提交视为"状态未知"，不得自动重试。
//     驱动若已经生成 goal 标识，必须把它放进 ActionHandle.GoalID，使调用方
//     之后仍能 ActionStatus / CancelAction（见该字段注释）。
//   - CancelAction 是**幂等**的：goal 已经结束、本就不存在或 GoalID 为空时
//     返回 nil。链路级失败，或设备/服务端明确拒绝取消时返回 error —— 后者
//     表示取消请求可能未被接受，调用方仍应以 ActionStatus 的终态为准。
//     取消是"请求"而不是"保证"。
//   - ActionStatus 必须返回与 refs 等长、同序的结果；不认识的 goal 填
//     State=UNKNOWN 而不是 error。只有链路级失败才返回 error。
//   - 实现必须在网关重启后（插件进程未重启）仍能回答已有 goal 的状态；
//     插件进程重启会丢失内存中的 goal 注册表，此时返回 UNKNOWN 即可。
type Actioner interface {
	SendAction(req ActionRequest) (ActionHandle, error)
	CancelAction(ref ActionRef) error
	ActionStatus(refs []ActionRef) ([]ActionStatus, error)
}
