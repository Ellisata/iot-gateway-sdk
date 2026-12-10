// SPDX-License-Identifier: Apache-2.0
// Copyright (c) 2026 Edwin and iot-gateway contributors

package driver

import "context"

// 事件推送（Streamer）相关的契约。
//
// 与 Writer 一样是**可选能力**：driver.Driver 仍然只有五个方法，需要推送的
// 协议额外实现 Streamer，并在 driversdk.Meta.Protocols[].Streaming 里声明。
// 引入不递增 APIVersion：旧网关不声明就不会调用，旧插件不实现就不会被包装。
//
// 与 Read 的分工：Read 回答"现在这一批点位是什么值"，是拉取语义；Stream 回答
// "点位变了"，是事件语义。网关在流健康时跳过该设备的周期轮询，流断开后自动
// 回落到 Read，因此**实现者必须保证两条路径看到的是同一份数据**，否则降级前后
// 会出现跳变。

// StreamEvent 一批点位事件。
//
// 一次事件可以只包含发生变化的部分点位，不要求与 Stream 的 addrs 等长或同序；
// 网关按 DeviceAddressID 对齐。第一次事件**必须**覆盖全部 addrs（全量快照），
// 否则那些在 Stream 启动后一直没变的点位在跳过轮询期间没有任何值。
type StreamEvent struct {
	Results []ReadResult
}

// Streamer 由支持事件推送的驱动实现。
//
// 契约：
//
//   - 只在 Connect 成功之后调用；addrs 在整个流生命周期内不变。
//
//   - Stream 必须**尽快返回**（只做订阅/登记，不阻塞到第一条数据），并在
//     返回前把初始全量快照写入 channel。插件会话锁在 Stream 返回前仍然持有，
//     慢初始化会挡住同一设备的 Read/Write（反过来，一条在途的慢 Read 也会让
//     Stream 的登记推迟，见下文 channel 容量那条）。
//
//   - 返回的 channel 在 ctx 取消或链路断开时**必须关闭**；关闭后不得再发送。
//     网关把 channel 关闭视为"流结束"，立即恢复周期轮询并触发重连。
//
//   - 事件生产不得阻塞读协程：channel 必须有界且**容量至少为 1（建议 ≥2）**，
//     满了丢弃并计数（可以只在日志里体现），绝不无限缓冲。
//
//     容量为 0 的 channel 在这套契约下是**不可用**的：初始快照要在 Stream
//     返回前写入，而此刻还没有消费者（网关要等 open 应答返回后才会开始拉取），
//     普通发送会阻塞在 Stream 里并一直持有插件会话锁；改用 select/default
//     非阻塞写法则首帧被静默丢弃。稳态同理 —— 网关按长轮询节奏取件，容量 0
//     会让几乎每条事件都被丢弃。首帧用普通发送即可（此刻 channel 是空的），
//     不要用 select/default，否则首帧会被无声丢掉。
//
//   - 必须与 Read/Write/IsConnected 并发安全；网关不会在消费 channel 时持有
//     会话锁。ROS 2 这类"后台收包、Read 取快照"的驱动，Stream 只是把同一个
//     收包协程的结果再扇出一份。
//
//   - 源端静默（订阅类协议里 topic 超过新鲜度窗口没有新报文）时，实现应发出
//     QualityBadStale 事件；跳过轮询期间没有别的东西会更新质量码。持续静默
//     期间应按窗口反复发出（不是只发一次翻转边沿）—— 点位质量报警按"连续
//     失败 N 次"去抖，只发一次永远累计不到阈值。恢复后立即回到 Good。
//
//   - Stream 返回 error 只表示**建立流失败**（不支持、未连接、配置错误）。
//     流运行中的链路错误通过关闭 channel 表达。
type Streamer interface {
	Stream(ctx context.Context, addrs []DeviceAddress) (<-chan StreamEvent, error)
}
