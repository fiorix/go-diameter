// Copyright 2013-2015 go-diameter authors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package sm

import (
	"testing"
	"time"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/avp"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"github.com/fiorix/go-diameter/v4/diam/diamtest"
	"github.com/fiorix/go-diameter/v4/diam/dict"
	"github.com/fiorix/go-diameter/v4/diam/sm/smparser"
)

// These tests use dictionary, settings and functions from sm_test.go.

func TestHandleDWR(t *testing.T) {
	sm := New(serverSettings)
	srv := diamtest.NewServer(sm, dict.Default)
	defer srv.Close()
	mc := make(chan *diam.Message, 1)
	mux := diam.NewServeMux()
	mux.HandleFunc("CEA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	mux.HandleFunc("DWA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	cli, err := diam.Dial(srv.Addr, mux, dict.Default)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	// Send CER first.
	m := diam.NewRequest(diam.CapabilitiesExchange, 1001, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	m.NewAVP(avp.HostIPAddress, avp.Mbit, 0, localhostAddress)
	m.NewAVP(avp.VendorID, avp.Mbit, 0, clientSettings.VendorID)
	m.NewAVP(avp.ProductName, 0, 0, clientSettings.ProductName)
	m.NewAVP(avp.OriginStateID, avp.Mbit, 0, datatype.Unsigned32(1))
	m.NewAVP(avp.AcctApplicationID, avp.Mbit, 0, datatype.Unsigned32(1001))
	m.NewAVP(avp.FirmwareRevision, 0, 0, clientSettings.FirmwareRevision)
	_, err = m.WriteTo(cli)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		if !testResultCode(resp, diam.Success) {
			t.Fatalf("Unexpected result code for CEA.\n%s", resp)
		}
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("No CEA received")
	}
	// Send DWR.
	m = diam.NewRequest(diam.DeviceWatchdog, 0, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	m.NewAVP(avp.OriginStateID, avp.Mbit, 0, datatype.Unsigned32(1))
	_, err = m.WriteTo(cli)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		if !testResultCode(resp, diam.Success) {
			t.Fatalf("Unexpected result code for DWA.\n%s", resp)
		}
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("No DWA received")
	}
}

func TestHandleDWR_Fail(t *testing.T) {
	sm := New(serverSettings)
	srv := diamtest.NewServer(sm, dict.Default)
	defer srv.Close()
	mc := make(chan *diam.Message, 1)
	mux := diam.NewServeMux()
	mux.HandleFunc("CEA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	mux.HandleFunc("DWA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	cli, err := diam.Dial(srv.Addr, mux, dict.Default)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	// Send CER first.
	m := diam.NewRequest(diam.CapabilitiesExchange, 1001, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	m.NewAVP(avp.HostIPAddress, avp.Mbit, 0, localhostAddress)
	m.NewAVP(avp.VendorID, avp.Mbit, 0, clientSettings.VendorID)
	m.NewAVP(avp.ProductName, 0, 0, clientSettings.ProductName)
	m.NewAVP(avp.OriginStateID, avp.Mbit, 0, datatype.Unsigned32(1))
	m.NewAVP(avp.AcctApplicationID, avp.Mbit, 0, datatype.Unsigned32(1001))
	m.NewAVP(avp.FirmwareRevision, 0, 0, clientSettings.FirmwareRevision)
	_, err = m.WriteTo(cli)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		if !testResultCode(resp, diam.Success) {
			t.Fatalf("Unexpected result code for CEA.\n%s", resp)
		}
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("No CEA received")
	}
	// Send broken DWR (missing Origin-Host, etc).
	m = diam.NewRequest(diam.DeviceWatchdog, 0, dict.Default)
	_, err = m.WriteTo(cli)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-sm.ErrorReports():
		if err.Error != smparser.ErrMissingOriginHost {
			t.Fatalf("Unexpected error. Want ErrMissingOriginHost, have %#v", err.Error)
		}
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("No DWA received")
	}
}

// TestHandleDWR_OriginStateID asserts that the DWA carries the configured
// Origin-State-Id. Regression test: handleDWR used to append the AVP to the
// received request instead of the answer, so it never reached the wire.
func TestHandleDWR_OriginStateID(t *testing.T) {
	sm := New(serverSettings)
	srv := diamtest.NewServer(sm, dict.Default)
	defer srv.Close()
	mc := make(chan *diam.Message, 1)
	mux := diam.NewServeMux()
	mux.HandleFunc("CEA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	mux.HandleFunc("DWA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	cli, err := diam.Dial(srv.Addr, mux, dict.Default)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	// Send CER first to complete the handshake.
	m := diam.NewRequest(diam.CapabilitiesExchange, 1001, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	m.NewAVP(avp.HostIPAddress, avp.Mbit, 0, localhostAddress)
	m.NewAVP(avp.VendorID, avp.Mbit, 0, clientSettings.VendorID)
	m.NewAVP(avp.ProductName, 0, 0, clientSettings.ProductName)
	m.NewAVP(avp.AcctApplicationID, avp.Mbit, 0, datatype.Unsigned32(1001))
	if _, err = m.WriteTo(cli); err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		if !testResultCode(resp, diam.Success) {
			t.Fatalf("Unexpected result code for CEA.\n%s", resp)
		}
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("No CEA received")
	}
	// Send DWR and inspect the answer.
	m = diam.NewRequest(diam.DeviceWatchdog, 0, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	if _, err = m.WriteTo(cli); err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		osid, err := resp.FindAVP(avp.OriginStateID, 0)
		if err != nil {
			t.Fatalf("DWA is missing Origin-State-Id (server has it configured).\n%s", resp)
		}
		got, ok := osid.Data.(datatype.Unsigned32)
		if !ok {
			t.Fatalf("Origin-State-Id has unexpected type %T", osid.Data)
		}
		if got != serverSettings.OriginStateID {
			t.Errorf("Origin-State-Id: got %d, want %d", got, serverSettings.OriginStateID)
		}
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("No DWA received")
	}
}

// TestHandleDWR_BeforeCER checks that a DWR sent as the first message on a
// connection, before any CER, is not answered (RFC 6733 §5.6.1).
func TestHandleDWR_BeforeCER(t *testing.T) {
	sm := New(serverSettings)
	srv := diamtest.NewServer(sm, dict.Default)
	defer srv.Close()
	mc := make(chan *diam.Message, 1)
	mux := diam.NewServeMux()
	mux.HandleFunc("DWA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	cli, err := diam.Dial(srv.Addr, mux, dict.Default)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	m := diam.NewRequest(diam.DeviceWatchdog, 0, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	if _, err = m.WriteTo(cli); err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		t.Fatalf("DWR before CER was answered.\n%s", resp)
	case err := <-mux.ErrorReports():
		t.Fatal(err)
	case <-time.After(500 * time.Millisecond):
	}
}

// dwrOverrideClient dials srv and returns the client connection with a
// channel that receives every CEA and DWA from the server.
func dwrOverrideClient(t *testing.T, srv *diamtest.Server) (diam.Conn, chan *diam.Message) {
	t.Helper()
	mc := make(chan *diam.Message, 2)
	mux := diam.NewServeMux()
	mux.HandleFunc("CEA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	mux.HandleFunc("DWA", func(c diam.Conn, m *diam.Message) {
		mc <- m
	})
	cli, err := diam.Dial(srv.Addr, mux, dict.Default)
	if err != nil {
		t.Fatal(err)
	}
	return cli, mc
}

func sendTestCER(t *testing.T, cli diam.Conn, mc chan *diam.Message) {
	t.Helper()
	m := diam.NewRequest(diam.CapabilitiesExchange, 1001, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	m.NewAVP(avp.HostIPAddress, avp.Mbit, 0, localhostAddress)
	m.NewAVP(avp.VendorID, avp.Mbit, 0, clientSettings.VendorID)
	m.NewAVP(avp.ProductName, 0, 0, clientSettings.ProductName)
	m.NewAVP(avp.AcctApplicationID, avp.Mbit, 0, datatype.Unsigned32(1001))
	if _, err := m.WriteTo(cli); err != nil {
		t.Fatal(err)
	}
	select {
	case resp := <-mc:
		if !testResultCode(resp, diam.Success) {
			t.Fatalf("Unexpected result code for CEA.\n%s", resp)
		}
	case <-time.After(time.Second):
		t.Fatal("No CEA received")
	}
}

func sendTestDWR(t *testing.T, cli diam.Conn) {
	t.Helper()
	m := diam.NewRequest(diam.DeviceWatchdog, 0, dict.Default)
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, clientSettings.OriginHost)
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, clientSettings.OriginRealm)
	if _, err := m.WriteTo(cli); err != nil {
		t.Fatal(err)
	}
}

func testOriginHost(t *testing.T, m *diam.Message) datatype.DiameterIdentity {
	t.Helper()
	oh, err := m.FindAVP(avp.OriginHost, 0)
	if err != nil {
		t.Fatalf("DWA without Origin-Host: %v\n%s", err, m)
	}
	return oh.Data.(datatype.DiameterIdentity)
}

// customDWR answers DWR with a DWA carrying the given Origin-Host, so the
// test can tell which handler wrote the answer.
func customDWR(host datatype.DiameterIdentity, called chan struct{}) diam.HandlerFunc {
	return func(c diam.Conn, m *diam.Message) {
		called <- struct{}{}
		a := m.Answer(diam.Success)
		a.NewAVP(avp.OriginHost, avp.Mbit, 0, host)
		a.NewAVP(avp.OriginRealm, avp.Mbit, 0, serverSettings.OriginRealm)
		a.WriteTo(c)
	}
}

func TestHandleDWR_OverrideRejectedByDefault(t *testing.T) {
	sm := New(serverSettings)
	srv := diamtest.NewServer(sm, dict.Default)
	defer srv.Close()
	called := make(chan struct{}, 2)
	sm.HandleFunc("DWR", customDWR("custom", called))
	select {
	case err := <-sm.ErrorReports():
		if err == nil || err.Error == nil {
			t.Fatal("Expecting an error for the DWR handler")
		}
	case <-time.After(time.Second):
		t.Fatal("Timed out waiting for the DWR handler error")
	}
	sm.HandleIdx(baseDWRIdx, customDWR("custom", called))
	select {
	case err := <-sm.ErrorReports():
		if err == nil || err.Error == nil {
			t.Fatal("Expecting an error for the DWR index handler")
		}
	case <-time.After(time.Second):
		t.Fatal("Timed out waiting for the DWR index handler error")
	}
	cli, mc := dwrOverrideClient(t, srv)
	defer cli.Close()
	sendTestCER(t, cli, mc)
	sendTestDWR(t, cli)
	select {
	case resp := <-mc:
		if host := testOriginHost(t, resp); host != serverSettings.OriginHost {
			t.Fatalf("DWA written by Origin-Host %q, want the built-in %q", host, serverSettings.OriginHost)
		}
	case <-time.After(time.Second):
		t.Fatal("No DWA received")
	}
	select {
	case <-called:
		t.Fatal("Application DWR handler ran without AllowDWROverride")
	default:
	}
}

func TestHandleDWR_Override(t *testing.T) {
	for _, tc := range []struct {
		name     string
		register func(*StateMachine, diam.HandlerFunc)
	}{
		{"HandleFunc", func(sm *StateMachine, h diam.HandlerFunc) { sm.HandleFunc("DWR", h) }},
		{"Handle", func(sm *StateMachine, h diam.HandlerFunc) { sm.Handle("DWR", h) }},
		{"HandleIdx", func(sm *StateMachine, h diam.HandlerFunc) { sm.HandleIdx(baseDWRIdx, h) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := *serverSettings
			settings.AllowDWROverride = true
			sm := New(&settings)
			srv := diamtest.NewServer(sm, dict.Default)
			defer srv.Close()
			called := make(chan struct{}, 2)
			tc.register(sm, customDWR("custom", called))
			select {
			case err := <-sm.ErrorReports():
				t.Fatalf("Unexpected error registering the DWR handler: %v", err)
			default:
			}
			cli, mc := dwrOverrideClient(t, srv)
			defer cli.Close()
			sendTestCER(t, cli, mc)
			sendTestDWR(t, cli)
			select {
			case resp := <-mc:
				if host := testOriginHost(t, resp); host != "custom" {
					t.Fatalf("DWA written by Origin-Host %q, want the application handler", host)
				}
			case err := <-sm.ErrorReports():
				t.Fatal(err)
			case <-time.After(time.Second):
				t.Fatal("No DWA received")
			}
			select {
			case <-called:
			default:
				t.Fatal("Application DWR handler did not run")
			}
		})
	}
}

func TestHandleDWR_OverrideNeedsHandshake(t *testing.T) {
	settings := *serverSettings
	settings.AllowDWROverride = true
	sm := New(&settings)
	srv := diamtest.NewServer(sm, dict.Default)
	defer srv.Close()
	called := make(chan struct{}, 2)
	sm.HandleFunc("DWR", customDWR("custom", called))
	cli, mc := dwrOverrideClient(t, srv)
	defer cli.Close()
	// DWR before CER must not reach the application handler.
	sendTestDWR(t, cli)
	select {
	case <-called:
		t.Fatal("Application DWR handler ran before the handshake")
	case resp := <-mc:
		t.Fatalf("Unexpected answer before the handshake:\n%s", resp)
	case <-time.After(200 * time.Millisecond):
	}
	sendTestCER(t, cli, mc)
	sendTestDWR(t, cli)
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("Application DWR handler did not run after the handshake")
	}
}
