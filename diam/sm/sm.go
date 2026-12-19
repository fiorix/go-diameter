// Copyright 2013-2015 go-diameter authors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package sm

import (
	"fmt"
	"time"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"github.com/fiorix/go-diameter/v4/diam/dict"
	"github.com/fiorix/go-diameter/v4/diam/sm/smpeer"
)

// SupportedApp holds properties of each locally supported App
type SupportedApp struct {
	ID      uint32
	AppType string
	Vendor  uint32
}

// PrepareSupportedApps prepares a list of locally supported apps
func PrepareSupportedApps(d *dict.Parser) []*SupportedApp {
	locallySupportedApps := []*SupportedApp{}
	for _, app := range d.Apps() {
		if app.ID == 0 {
			continue
		}
		addApp := new(SupportedApp)
		addApp.ID = app.ID
		addApp.AppType = app.Type
		for _, vendor := range app.Vendor {
			addApp.Vendor = vendor.ID
		}
		locallySupportedApps = append(locallySupportedApps, addApp)
	}
	return locallySupportedApps
}

// Settings used to configure the state machine with AVPs to be added
// to CER on clients or CEA on servers.
type Settings struct {
	OriginHost  datatype.DiameterIdentity
	OriginRealm datatype.DiameterIdentity
	VendorID    datatype.Unsigned32
	ProductName datatype.UTF8String

	// OriginStateID is this peer's Origin-State-Id (RFC 6733 section 8.16),
	// sent in its CER or CEA and in its DWR or DWA. It is optional, and not
	// added if unset.
	//
	// May be set to datatype.Unsigned32(time.Now().Unix()).
	OriginStateID datatype.Unsigned32

	// FirmwareRevision is optional, and not added if unset.
	FirmwareRevision datatype.Unsigned32

	// HostIPAddress is optional for both clients and servers, when not set local
	// host IP address is used.
	//
	// This property may be set when the IP address of the host sending/receiving
	// the request is different from the configured allowed IPs in the other end,
	// for example when using a VPN or a gateway.
	//
	HostIPAddresses []datatype.Address
	//
	// Deprecated: HostIPAddress is depreciated, use HostIPAddresses instead
	HostIPAddress datatype.Address

	// Dict is an optional dictionary parser. If nil, dict.Default is used.
	Dict *dict.Parser

	// OnCER, if non-nil, is invoked when a CER is received, before the
	// state machine processes it. Useful for logging, metrics, or access
	// control. The default handshake logic runs after OnCER returns.
	// Closing the connection from the hook is honored and aborts the
	// handshake.
	OnCER diam.HandlerFunc

	// OnCEA, if non-nil, is invoked immediately before a CEA is sent (both
	// the success CEA and the error CEA). Useful for logging or metrics.
	OnCEA diam.HandlerFunc

	// OnDWR, if non-nil, is invoked when a DWR is received (after the
	// peer has passed the handshake) before the state machine responds
	// with DWA. Same semantics as OnCER.
	OnDWR diam.HandlerFunc

	// OnDWA, if non-nil, is invoked immediately before a DWA is sent in
	// response to a peer DWR. Useful for logging or metrics.
	OnDWA diam.HandlerFunc

	// HandshakeTimeout bounds how long a connection accepted by a
	// diam.Server may stay open without completing the capabilities
	// exchange (RFC 6733 §5.6.1). Zero means DefaultHandshakeTimeout; a
	// negative value disables the limit. It does not apply to connections
	// the state machine dials as a client.
	HandshakeTimeout time.Duration

	// AllowDWROverride lets the application register its own handler
	// for DWR with Handle, HandleFunc or HandleIdx, replacing the
	// built-in one that answers with DWA. The application handler then
	// owns the DWA, which is useful when every write on a connection
	// must go through the application, for example to serialize writes
	// or bound them with a deadline. Like other application handlers,
	// it only runs after the peer has passed the CER/CEA handshake.
	// OnDWR and OnDWA belong to the built-in handler and do not run once
	// it is replaced.
	//
	// When unset, DWR stays reserved to the state machine and an attempt
	// to register a handler for it is reported on ErrorReports.
	AllowDWROverride bool
}

// DefaultHandshakeTimeout is the HandshakeTimeout used when Settings leaves
// it zero.
const DefaultHandshakeTimeout = 30 * time.Second

var (
	baseCERIdx = diam.CommandIndex{AppID: 0, Code: diam.CapabilitiesExchange, Request: true}
	baseCEAIdx = diam.CommandIndex{AppID: 0, Code: diam.CapabilitiesExchange, Request: false}
	baseDWRIdx = diam.CommandIndex{AppID: 0, Code: diam.DeviceWatchdog, Request: true}
)

// StateMachine is a specialized type of diam.ServeMux that handles
// the CER/CEA handshake and DWR/DWA messages for clients or servers.
//
// Other handlers registered in the state machine are only executed
// after the peer has passed the initial CER/CEA handshake.
type StateMachine struct {
	cfg           *Settings
	mux           *diam.ServeMux
	hsNotifyc     chan diam.Conn // handshake notifier
	supportedApps []*SupportedApp
}

// New creates and initializes a new StateMachine for clients or servers.
// If settings.Dict is nil, dict.Default is used.
func New(settings *Settings) *StateMachine {
	if len(settings.HostIPAddresses) == 0 && len(settings.HostIPAddress) > 0 {
		settings.HostIPAddresses = []datatype.Address{settings.HostIPAddress}
	}
	dp := settings.Dict
	if dp == nil {
		dp = dict.Default
	}
	sm := &StateMachine{
		cfg:           settings,
		mux:           diam.NewServeMux(),
		hsNotifyc:     make(chan diam.Conn, 1000),
		supportedApps: PrepareSupportedApps(dp),
	}
	cerHandler := chainPreHook(settings.OnCER, handleCER(sm))
	dwrHandler := chainPreHook(settings.OnDWR, handleDWR(sm))
	sm.mux.Handle("CER", cerHandler)
	sm.mux.Handle("DWR", handshakeOK(dwrHandler))
	sm.mux.HandleIdx(baseCERIdx, cerHandler)
	sm.mux.HandleIdx(baseDWRIdx, handshakeOK(dwrHandler))
	return sm
}

// chainPreHook returns a HandlerFunc that invokes pre (if non-nil) before
// next. Used to install the Settings.OnCER / Settings.OnDWR hooks without
// changing the default handler.
func chainPreHook(pre diam.HandlerFunc, next diam.HandlerFunc) diam.HandlerFunc {
	if pre == nil {
		return next
	}
	return func(c diam.Conn, m *diam.Message) {
		pre(c, m)
		next(c, m)
	}
}

// Settings return the Settings object used by this StateMachine.
func (sm *StateMachine) Settings() *Settings {
	return sm.cfg
}

// ServeDIAM implements the diam.Handler interface.
func (sm *StateMachine) ServeDIAM(c diam.Conn, m *diam.Message) {
	sm.mux.ServeDIAM(c, m)
}

// HandleAccept implements diam.AcceptHandler. It closes c if the peer has not
// completed the capabilities exchange within the handshake timeout. The
// returned function stops the timer, so a closed connection is not retained
// until the timeout expires.
func (sm *StateMachine) HandleAccept(c diam.Conn) func() {
	d := sm.handshakeTimeout()
	if d < 0 {
		return nil
	}
	t := time.AfterFunc(d, func() {
		if _, ok := smpeer.FromContext(c.Context()); !ok {
			c.Close()
		}
	})
	return func() { t.Stop() }
}

func (sm *StateMachine) handshakeTimeout() time.Duration {
	if sm.cfg.HandshakeTimeout == 0 {
		return DefaultHandshakeTimeout
	}
	return sm.cfg.HandshakeTimeout
}

// Handle implements the diam.Handler interface.
func (sm *StateMachine) Handle(cmd string, handler diam.Handler) {
	sm.HandleFunc(cmd, handler.ServeDIAM)
}

func (sm *StateMachine) HandleIdx(cmd diam.CommandIndex, handler diam.Handler) {
	switch cmd {
	case baseDWRIdx:
		if sm.cfg.AllowDWROverride {
			sm.mux.HandleIdx(cmd, handshakeOK(handler.ServeDIAM))
			return
		}
		sm.Error(&diam.ErrorReport{
			Error: fmt.Errorf("cannot overwrite %v command in the state machine", cmd),
		})
	case baseCERIdx, baseCEAIdx:
		sm.Error(&diam.ErrorReport{
			Error: fmt.Errorf("cannot overwrite %v command in the state machine", cmd),
		})
	default:
		sm.mux.HandleIdx(cmd, handshakeOK(handler.ServeDIAM))
	}
}

// HandleFunc implements the diam.Handler interface.
func (sm *StateMachine) HandleFunc(cmd string, handler diam.HandlerFunc) {
	switch cmd {
	case "DWR":
		if sm.cfg.AllowDWROverride {
			// DWR is dispatched by its command index first, so both
			// registrations are replaced.
			sm.mux.Handle(cmd, handshakeOK(handler))
			sm.mux.HandleIdx(baseDWRIdx, handshakeOK(handler))
			return
		}
		sm.Error(&diam.ErrorReport{
			Error: fmt.Errorf("cannot overwrite %s command in the state machine", cmd),
		})
	case "CER", "CEA":
		sm.Error(&diam.ErrorReport{
			Error: fmt.Errorf("cannot overwrite %s command in the state machine", cmd),
		})
	default:
		sm.mux.Handle(cmd, handshakeOK(handler))
	}
}

// Error implements the diam.ErrorReporter interface.
func (sm *StateMachine) Error(err *diam.ErrorReport) {
	sm.mux.Error(err)
}

// ErrorReports implement the diam.ErrorReporter interface.
func (sm *StateMachine) ErrorReports() <-chan *diam.ErrorReport {
	return sm.mux.ErrorReports()
}

// HandshakeNotify implements the HandshakeNotifier interface.
func (sm *StateMachine) HandshakeNotify() <-chan diam.Conn {
	return sm.hsNotifyc
}

// The HandshakeNotifier interface is implemented by Handlers
// that allow detecting peers that have passed the CER/CEA
// handshake.
type HandshakeNotifier interface {
	// HandshakeNotify returns a channel that receives
	// a peer's diam.Conn after it passes the handshake.
	HandshakeNotify() <-chan diam.Conn
}

// handshakeOK is a wrapper for state machine handlers that only
// calls the designated handler function if the peer has passed the
// CER/CEA handshake.
type handshakeOK diam.HandlerFunc

// ServeDIAM implements the diam.Handler interface.
func (f handshakeOK) ServeDIAM(c diam.Conn, m *diam.Message) {
	if _, ok := smpeer.FromContext(c.Context()); ok {
		f(c, m)
	}
}
