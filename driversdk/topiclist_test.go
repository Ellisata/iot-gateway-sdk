// SPDX-License-Identifier: Apache-2.0
// Copyright (c) 2026 Edwin and iot-gateway contributors

package driversdk_test

import (
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"github.com/Ellisata/iot-gateway-sdk/driversdk"
	"github.com/Ellisata/iot-gateway-sdk/pluginwire"
)

// ==================== 条目列表查询（listTopics） ====================

// topicListConst 条目列表用例的协议名。与 testProtocol 分开，便于构造
// "声明了 TopicList 的协议"与"没声明的协议"并存的 Meta。
const topicListConst = "Test.Plugin.TopicList"

func topicListMeta(maxBudgetMs int) driversdk.Meta {
	m := testMeta()
	m.Protocols = append(m.Protocols, driversdk.Protocol{
		Name: topicListConst,
		TopicList: &driver.TopicListSpec{
			Title:       "测试读取列表",
			MaxBudgetMs: maxBudgetMs,
		},
	})
	return m
}

func topicListFactories() driversdk.Factories {
	return driversdk.Factories{
		testProtocol:   func() driver.Driver { return &stubDriver{} },
		topicListConst: func() driver.Driver { return &stubDriver{} },
	}
}

// TestMetaValidateTopicList 条目列表能力声明的启动期校验。
func TestMetaValidateTopicList(t *testing.T) {
	base := func() driversdk.Meta {
		m := testMeta()
		m.Protocols = []driversdk.Protocol{{
			Name: "Test.Plugin.TopicList",
			TopicList: &driver.TopicListSpec{
				Title:       "读取列表",
				MaxBudgetMs: 3000,
			},
		}}
		return m
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("合法 TopicList 声明应通过: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(*driversdk.Meta)
		wantSub string
	}{
		{"Title 为空", func(m *driversdk.Meta) { m.Protocols[0].TopicList.Title = "  " }, "Title"},
		{"预算过低", func(m *driversdk.Meta) { m.Protocols[0].TopicList.MaxBudgetMs = 10 }, "MaxBudgetMs"},
		{"预算过高", func(m *driversdk.Meta) { m.Protocols[0].TopicList.MaxBudgetMs = 600000 }, "MaxBudgetMs"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := base()
			c.mutate(&m)
			err := m.Validate()
			if err == nil {
				t.Fatal("应校验失败")
			}
			if !strings.Contains(err.Error(), c.wantSub) {
				t.Fatalf("错误信息 %q 未包含 %q", err.Error(), c.wantSub)
			}
		})
	}

	// 未声明 TopicList 是正常状态。
	if err := testMeta().Validate(); err != nil {
		t.Fatalf("未声明 TopicList 的 Meta 必须合法: %v", err)
	}

	// 串口独占协议允许声明它（与 Discovery 相反，理由见 Protocol.TopicList 注释）。
	serial := base()
	serial.Protocols[0].SerialExclusive = true
	if err := serial.Validate(); err != nil {
		t.Fatalf("串口协议声明 TopicList 必须合法: %v", err)
	}
}

// TestServeRejectsTopicListWithoutLister 声明了 TopicList 却没有 lister 必须启动失败。
func TestServeRejectsTopicListWithoutLister(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	err := driversdk.ServeConn(server, topicListFactories(), topicListMeta(1000), driversdk.Capabilities{})
	if err == nil {
		t.Fatal("声明了 TopicList 却没有 lister，应启动失败")
	}
	if !strings.Contains(err.Error(), topicListConst) {
		t.Errorf("错误应指明是哪个协议，实际 %v", err)
	}
}

// TestServeWarnsOnUnusedTopicLister 多余的 lister 只警告不拒绝（与 prober/finder 对称）。
func TestServeWarnsOnUnusedTopicLister(t *testing.T) {
	client, server := net.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- driversdk.ServeConn(server, testFactories(func() driver.Driver {
			return &stubDriver{}
		}), testMeta(), driversdk.Capabilities{
			TopicListers: driversdk.TopicListers{
				"Not.Declared": func(driversdk.ListTopicsRequest) (*driver.TopicListResult, error) {
					return &driver.TopicListResult{}, nil
				},
			},
		})
	}()
	t.Cleanup(func() { _ = client.Close(); <-done })

	c := newRPCClient(t, client)
	if resp := c.call(pluginwire.MethodDescribe, struct{}{}); resp.Error != nil {
		t.Fatalf("多余的 lister 不该导致启动失败: %v", resp.Error)
	}
}

// TestServeRoutesListTopicsToListers listTopics 必须把请求交给对的协议并透传配置与预算。
func TestServeRoutesListTopicsToListers(t *testing.T) {
	client, server := net.Pipe()
	done := make(chan error, 1)

	var got driversdk.ListTopicsRequest
	listers := driversdk.TopicListers{
		topicListConst: func(req driversdk.ListTopicsRequest) (*driver.TopicListResult, error) {
			got = req
			return &driver.TopicListResult{
				Topics: []driver.TopicInfo{
					{Name: "/joint_states", Type: "sensor_msgs/msg/JointState"},
					{Name: "/tf"},
				},
				ElapsedMs: 42,
			}, nil
		},
	}

	go func() {
		done <- driversdk.ServeConn(server, topicListFactories(), topicListMeta(2500), driversdk.Capabilities{TopicListers: listers})
	}()
	t.Cleanup(func() { _ = client.Close(); <-done })

	c := newRPCClient(t, client)
	const protoJSON = `{"url":"ws://10.0.0.9:9090"}`
	resp := c.call(pluginwire.MethodListTopics, driversdk.ListTopicsParams{
		Protocol:     topicListConst,
		ProtocolJSON: protoJSON,
		BudgetMs:     2000,
	})
	if resp.Error != nil {
		t.Fatalf("listTopics 返回错误: %v", resp.Error)
	}

	var reply driversdk.ListTopicsReply
	if err := pluginwire.DecodeBody(resp.Codec, resp.Result, &reply); err != nil {
		t.Fatalf("解析应答: %v", err)
	}
	if len(reply.Topics) != 2 || reply.Topics[0].Name != "/joint_states" ||
		reply.Topics[0].Type != "sensor_msgs/msg/JointState" || reply.Topics[1].Type != "" {
		t.Fatalf("应答内容不对: %+v", reply.Topics)
	}
	if reply.ElapsedMs != 42 {
		t.Errorf("ElapsedMs = %d，期望 42", reply.ElapsedMs)
	}

	if got.Protocol != topicListConst {
		t.Errorf("Protocol = %q", got.Protocol)
	}
	if got.ProtocolJSON != protoJSON {
		t.Errorf("ProtocolJSON = %q，期望原样透传", got.ProtocolJSON)
	}
	// 预算取 min(请求 2000ms, 声明 2500ms) = 2000ms。
	if got.Budget != 2*time.Second {
		t.Errorf("Budget = %s，期望 2s", got.Budget)
	}
	if got.Deadline.IsZero() {
		t.Error("Deadline 不应为零值")
	}
}

// TestServeListTopicsBudgetClampedToMeta 请求值超过声明值时以声明值为准。
func TestServeListTopicsBudgetClampedToMeta(t *testing.T) {
	cases := []struct {
		name      string
		requested int
		want      time.Duration
	}{
		{"请求大于声明", 5000, 1500 * time.Millisecond},
		{"请求为零用声明", 0, 1500 * time.Millisecond},
		{"请求为负用声明", -1, 1500 * time.Millisecond},
		{"请求小于声明", 800, 800 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			done := make(chan error, 1)

			budgets := make(chan time.Duration, 1)
			listers := driversdk.TopicListers{
				topicListConst: func(req driversdk.ListTopicsRequest) (*driver.TopicListResult, error) {
					budgets <- req.Budget
					return &driver.TopicListResult{Topics: []driver.TopicInfo{}}, nil
				},
			}
			go func() {
				done <- driversdk.ServeConn(server, topicListFactories(), topicListMeta(1500), driversdk.Capabilities{TopicListers: listers})
			}()
			t.Cleanup(func() { _ = client.Close(); <-done })

			c := newRPCClient(t, client)
			if resp := c.call(pluginwire.MethodListTopics, driversdk.ListTopicsParams{
				Protocol: topicListConst, BudgetMs: tc.requested,
			}); resp.Error != nil {
				t.Fatalf("listTopics 返回错误: %v", resp.Error)
			}
			if got := <-budgets; got != tc.want {
				t.Errorf("Budget = %s，期望 %s", got, tc.want)
			}
		})
	}
}

// TestServeListTopicsUndeclaredProtocol 未声明能力的协议被派发时如实报错，不是空成功。
func TestServeListTopicsUndeclaredProtocol(t *testing.T) {
	client, server := net.Pipe()
	done := make(chan error, 1)

	listers := driversdk.TopicListers{
		topicListConst: func(driversdk.ListTopicsRequest) (*driver.TopicListResult, error) {
			return &driver.TopicListResult{}, nil
		},
	}
	go func() {
		done <- driversdk.ServeConn(server, topicListFactories(), topicListMeta(1000), driversdk.Capabilities{TopicListers: listers})
	}()
	t.Cleanup(func() { _ = client.Close(); <-done })

	c := newRPCClient(t, client)
	resp := c.call(pluginwire.MethodListTopics, driversdk.ListTopicsParams{Protocol: testProtocol})
	if resp.Error == nil {
		t.Fatal("未声明 TopicList 的协议应返回错误")
	}
	if !strings.Contains(resp.Error.Message, "does not support listing topics") {
		t.Errorf("错误信息不对: %q", resp.Error.Message)
	}
}

// TestServeListTopicsNilNormalized 返回 nil 结果时 Topics 必须序列化为 [] 而不是 null。
func TestServeListTopicsNilNormalized(t *testing.T) {
	client, server := net.Pipe()
	done := make(chan error, 1)

	listers := driversdk.TopicListers{
		topicListConst: func(driversdk.ListTopicsRequest) (*driver.TopicListResult, error) {
			return nil, nil
		},
	}
	go func() {
		done <- driversdk.ServeConn(server, topicListFactories(), topicListMeta(1000), driversdk.Capabilities{TopicListers: listers})
	}()
	t.Cleanup(func() { _ = client.Close(); <-done })

	c := newRPCClient(t, client)
	resp := c.call(pluginwire.MethodListTopics, driversdk.ListTopicsParams{Protocol: topicListConst})
	if resp.Error != nil {
		t.Fatalf("listTopics 返回错误: %v", resp.Error)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(resp.Result, &raw); err != nil {
		t.Fatalf("解析原始应答: %v (%s)", err, resp.Result)
	}
	if string(raw["topics"]) != "[]" {
		t.Errorf("topics = %s，期望 []", raw["topics"])
	}
}

// TestServeListTopicsErrorPropagated lister 的错误必须原样过线。
func TestServeListTopicsErrorPropagated(t *testing.T) {
	client, server := net.Pipe()
	done := make(chan error, 1)

	listers := driversdk.TopicListers{
		topicListConst: func(driversdk.ListTopicsRequest) (*driver.TopicListResult, error) {
			return nil, errors.New("连不上 rosbridge")
		},
	}
	go func() {
		done <- driversdk.ServeConn(server, topicListFactories(), topicListMeta(1000), driversdk.Capabilities{TopicListers: listers})
	}()
	t.Cleanup(func() { _ = client.Close(); <-done })

	c := newRPCClient(t, client)
	resp := c.call(pluginwire.MethodListTopics, driversdk.ListTopicsParams{Protocol: topicListConst})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "连不上 rosbridge") {
		t.Fatalf("lister 错误应透传，实际 %+v", resp.Error)
	}
}

// TestListTopicsParamsStayJSON 钉住 listTopics 的载荷编码：必须走 JSON。
func TestListTopicsParamsStayJSON(t *testing.T) {
	for name, v := range map[string]any{
		"ListTopicsParams": driversdk.ListTopicsParams{},
		"ListTopicsReply":  driversdk.ListTopicsReply{},
		"TopicInfo":        driver.TopicInfo{},
		"TopicListResult":  driver.TopicListResult{},
	} {
		_, codec, err := pluginwire.EncodeBody(v)
		if err != nil {
			t.Fatalf("%s 编码失败: %v", name, err)
		}
		if codec != pluginwire.CodecJSON {
			t.Errorf("%s 的编码是 %d，期望 JSON(%d)", name, codec, pluginwire.CodecJSON)
		}
	}
}
