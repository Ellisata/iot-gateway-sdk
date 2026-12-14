// SPDX-License-Identifier: Apache-2.0
// Copyright (c) 2026 Edwin and iot-gateway contributors

package driversdk_test

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"github.com/Ellisata/iot-gateway-sdk/driversdk"
	"github.com/Ellisata/iot-gateway-sdk/pluginwire"
)

// actionStubDriver 在 stubDriver 上补一个可编程的 Actioner。
type actionStubDriver struct {
	*stubDriver

	mu       sync.Mutex
	requests []driver.ActionRequest
	cancels  []driver.ActionRef
	statuses map[string]driver.ActionStatus
}

func (d *actionStubDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requests = append(d.requests, req)
	return driver.ActionHandle{Name: req.Name, GoalID: "goal-" + req.Name, Accepted: true}, nil
}

func (d *actionStubDriver) CancelAction(ref driver.ActionRef) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cancels = append(d.cancels, ref)
	return nil
}

func (d *actionStubDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]driver.ActionStatus, len(refs))
	for i, ref := range refs {
		if st, ok := d.statuses[ref.GoalID]; ok {
			out[i] = st
			continue
		}
		out[i] = driver.ActionStatus{Name: ref.Name, GoalID: ref.GoalID, State: driver.ActionStateUnknown}
	}
	return out, nil
}

func actionTestMeta() driversdk.Meta {
	m := testMeta()
	m.Protocols[0].Actions = true
	return m
}

func TestServeActionLifecycle(t *testing.T) {
	drv := &actionStubDriver{
		stubDriver: &stubDriver{},
		statuses: map[string]driver.ActionStatus{
			"goal-/pick": {Name: "/pick", GoalID: "goal-/pick", State: driver.ActionStateExecuting, FeedbackJSON: `{"ratio":0.5}`},
		},
	}
	conn := startServer(t, func() driver.Driver { return drv }, actionTestMeta())
	c := newRPCClient(t, conn)

	var cr driversdk.ConnectResult
	c.callOK(pluginwire.MethodConnect, driversdk.ConnectParams{Protocol: testProtocol}, &cr)

	var send driversdk.ActionSendReply
	c.callOK(pluginwire.MethodActionSend, driversdk.ActionSendParams{
		Session: cr.Session,
		Request: driver.ActionRequest{Name: "/pick", GoalJSON: `{"x":1}`},
	}, &send)
	if !send.Handle.Accepted || send.Handle.GoalID != "goal-/pick" {
		t.Fatalf("SendAction 结果 = %+v", send.Handle)
	}

	var status driversdk.ActionStatusReply
	c.callOK(pluginwire.MethodActionStatus, driversdk.ActionStatusParams{
		Session: cr.Session,
		Refs:    []driver.ActionRef{{Name: "/pick", GoalID: "goal-/pick"}},
	}, &status)
	if len(status.Statuses) != 1 || status.Statuses[0].State != driver.ActionStateExecuting {
		t.Fatalf("ActionStatus 结果 = %+v", status)
	}
	if status.Statuses[0].FeedbackJSON == "" {
		t.Error("反馈 JSON 应原样过线")
	}

	var cancel driversdk.ActionCancelReply
	c.callOK(pluginwire.MethodActionCancel, driversdk.ActionCancelParams{
		Session: cr.Session,
		Ref:     driver.ActionRef{Name: "/pick", GoalID: "goal-/pick"},
	}, &cancel)

	drv.mu.Lock()
	defer drv.mu.Unlock()
	if len(drv.requests) != 1 || drv.requests[0].GoalJSON != `{"x":1}` {
		t.Fatalf("驱动收到请求 = %+v", drv.requests)
	}
	if len(drv.cancels) != 1 || drv.cancels[0].GoalID != "goal-/pick" {
		t.Fatalf("驱动收到取消 = %+v", drv.cancels)
	}
}

// 协议没有声明 Actions 时，即使驱动实现了 Actioner 也必须拒绝。
func TestServeActionProtocolNotDeclared(t *testing.T) {
	drv := &actionStubDriver{stubDriver: &stubDriver{}}
	conn := startServer(t, func() driver.Driver { return drv }, testMeta())
	c := newRPCClient(t, conn)

	var cr driversdk.ConnectResult
	c.callOK(pluginwire.MethodConnect, driversdk.ConnectParams{Protocol: testProtocol}, &cr)

	f := c.call(pluginwire.MethodActionSend, driversdk.ActionSendParams{
		Session: cr.Session,
		Request: driver.ActionRequest{Name: "/pick"},
	})
	if f.Error == nil || !strings.Contains(f.Error.Message, "Actions") {
		t.Fatalf("期望 Actions 拒绝，得到 %+v", f.Error)
	}
}

// 声明 Actions 但工厂返回的实例没有实现 Actioner，必须在启动期失败。
func TestServeActionsRequireActioner(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	done := make(chan error, 1)
	go func() {
		done <- driversdk.ServeConn(server, testFactories(func() driver.Driver {
			return &stubDriver{}
		}), actionTestMeta(), driversdk.Capabilities{})
	}()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "driver.Actioner") {
			t.Fatalf("期望启动失败并提到 driver.Actioner，得到 %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeConn 未在 2s 内返回")
	}
}
