// Package divert implements pure-Go WinDivert 2.2 process-scoped packet interception,
// gVisor netstack forwarding, FakeIP SNI/Host sniffing, and kill-switch freezing.
package divert

import (
	"fmt"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	LayerNetwork        uint8 = 0
	LayerNetworkForward uint8 = 1
	LayerFlow           uint8 = 2
	LayerSocket         uint8 = 3
	LayerReflect        uint8 = 4

	FlagSniff    uint64 = 0x0001
	FlagDrop     uint64 = 0x0002
	FlagRecvOnly uint64 = 0x0004

	EventNetworkPacket   uint8 = 0
	EventFlowEstablished uint8 = 1
	EventFlowDeleted     uint8 = 2
	EventSocketBind      uint8 = 3
	EventSocketConnect   uint8 = 4
	EventSocketListen    uint8 = 5
	EventSocketAccept    uint8 = 6
	EventSocketClose     uint8 = 7

	ShutdownRecv uint32 = 1
	ShutdownSend uint32 = 2
	ShutdownBoth uint32 = 3

	ParamQueueLength uint32 = 0
	ParamQueueTime   uint32 = 1
	ParamQueueSize   uint32 = 2

	ProtoTCP uint8 = 6
	ProtoUDP uint8 = 17
)

// Address matches WinDivert 2.2 WINDIVERT_ADDRESS (80 bytes exact C ABI layout).
type Address struct {
	Timestamp int64
	Flags     uint32
	Reserved2 uint32
	Data      [64]byte
}

// DataNetwork maps the WINDIVERT_DATA_NETWORK union member.
type DataNetwork struct {
	IfIdx    uint32
	SubIfIdx uint32
}

// DataSocket maps the WINDIVERT_DATA_SOCKET union member.
type DataSocket struct {
	EndpointId       uint64
	ParentEndpointId uint64
	ProcessId        uint32
	LocalAddr        [4]uint32
	RemoteAddr       [4]uint32
	LocalPort        uint16
	RemotePort       uint16
	Protocol         uint8
}

func (a *Address) Layer() uint8     { return uint8(a.Flags & 0xFF) }
func (a *Address) Event() uint8     { return uint8((a.Flags >> 8) & 0xFF) }
func (a *Address) Sniffed() bool    { return (a.Flags & (1 << 16)) != 0 }
func (a *Address) Outbound() bool   { return (a.Flags & (1 << 17)) != 0 }
func (a *Address) Loopback() bool   { return (a.Flags & (1 << 18)) != 0 }
func (a *Address) Impostor() bool   { return (a.Flags & (1 << 19)) != 0 }
func (a *Address) IPv6() bool       { return (a.Flags & (1 << 20)) != 0 }
func (a *Address) SetOutbound(out bool) {
	if out {
		a.Flags |= 1 << 17
	} else {
		a.Flags &^= 1 << 17
	}
}
func (a *Address) SetImpostor(v bool) {
	if v {
		a.Flags |= 1 << 19
	} else {
		a.Flags &^= 1 << 19
	}
}
func (a *Address) ClearChecksumFlags() {
	// Clear IPChecksum (21), TCPChecksum (22), UDPChecksum (23) before WinDivertHelperCalcChecksums.
	a.Flags &^= (1 << 21) | (1 << 22) | (1 << 23)
}

func (a *Address) NetworkData() DataNetwork {
	return *(*DataNetwork)(unsafe.Pointer(&a.Data[0]))
}

func (a *Address) SetNetworkData(n DataNetwork) {
	*(*DataNetwork)(unsafe.Pointer(&a.Data[0])) = n
}

func (a *Address) SocketData() DataSocket {
	return *(*DataSocket)(unsafe.Pointer(&a.Data[0]))
}

// DLL wraps dynamically loaded WinDivert.dll entry points without CGO.
type DLL struct {
	mod                    *windows.LazyDLL
	procOpen               *windows.LazyProc
	procRecv               *windows.LazyProc
	procSend               *windows.LazyProc
	procClose              *windows.LazyProc
	procShutdown           *windows.LazyProc
	procSetParam           *windows.LazyProc
	procHelperCalcChecksum *windows.LazyProc
}

var (
	dllMu     sync.Mutex
	loadedDLL *DLL
	loadedDir string
)

// LoadDLL loads WinDivert.dll from dllPath (which must sit alongside WinDivert64.sys).
func LoadDLL(dllPath string) (*DLL, error) {
	absPath, err := filepath.Abs(dllPath)
	if err != nil {
		return nil, err
	}

	dllMu.Lock()
	defer dllMu.Unlock()

	if loadedDLL != nil && loadedDir == absPath {
		return loadedDLL, nil
	}

	mod := windows.NewLazyDLL(absPath)
	if err := mod.Load(); err != nil {
		return nil, fmt.Errorf("加载 WinDivert.dll 失败 (%s): %w", absPath, err)
	}

	d := &DLL{
		mod:                    mod,
		procOpen:               mod.NewProc("WinDivertOpen"),
		procRecv:               mod.NewProc("WinDivertRecv"),
		procSend:               mod.NewProc("WinDivertSend"),
		procClose:              mod.NewProc("WinDivertClose"),
		procShutdown:           mod.NewProc("WinDivertShutdown"),
		procSetParam:           mod.NewProc("WinDivertSetParam"),
		procHelperCalcChecksum: mod.NewProc("WinDivertHelperCalcChecksums"),
	}
	loadedDLL = d
	loadedDir = absPath
	return d, nil
}

// Handle wraps an opened WinDivert kernel handle.
type Handle struct {
	dll *DLL
	raw windows.Handle
}

// Open opens a WinDivert filter handle.
func (d *DLL) Open(filter string, layer uint8, priority int16, flags uint64) (*Handle, error) {
	filterBytes, err := syscall.BytePtrFromString(filter)
	if err != nil {
		return nil, err
	}
	r1, _, lastErr := d.procOpen.Call(
		uintptr(unsafe.Pointer(filterBytes)),
		uintptr(layer),
		uintptr(priority),
		uintptr(flags),
	)
	h := windows.Handle(r1)
	if h == windows.InvalidHandle || h == 0 {
		return nil, fmt.Errorf("WinDivertOpen(%q, layer=%d) failed: %w", filter, layer, lastErr)
	}
	return &Handle{dll: d, raw: h}, nil
}

// SetParam tunes WinDivert queue parameters.
func (h *Handle) SetParam(param uint32, value uint64) error {
	r1, _, err := h.dll.procSetParam.Call(uintptr(h.raw), uintptr(param), uintptr(value))
	if r1 == 0 {
		return fmt.Errorf("WinDivertSetParam(%d) failed: %w", param, err)
	}
	return nil
}

// Recv receives a single packet or event into buf.
func (h *Handle) Recv(buf []byte, addr *Address) (int, error) {
	var recvLen uint32
	var bufPtr uintptr
	if len(buf) > 0 {
		bufPtr = uintptr(unsafe.Pointer(&buf[0]))
	}
	r1, _, err := h.dll.procRecv.Call(
		uintptr(h.raw),
		bufPtr,
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&recvLen)),
		uintptr(unsafe.Pointer(addr)),
	)
	if r1 == 0 {
		return 0, err
	}
	return int(recvLen), nil
}

// Send injects or re-injects a packet.
func (h *Handle) Send(buf []byte, addr *Address) (int, error) {
	var sendLen uint32
	var bufPtr uintptr
	if len(buf) > 0 {
		bufPtr = uintptr(unsafe.Pointer(&buf[0]))
	}
	r1, _, err := h.dll.procSend.Call(
		uintptr(h.raw),
		bufPtr,
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&sendLen)),
		uintptr(unsafe.Pointer(addr)),
	)
	if r1 == 0 {
		return 0, err
	}
	return int(sendLen), nil
}

// CalcChecksums recalculates IPv4/TCP/UDP/ICMP checksums via WinDivertHelperCalcChecksums.
func (d *DLL) CalcChecksums(packet []byte, addr *Address, flags uint64) bool {
	if len(packet) == 0 {
		return false
	}
	var addrPtr uintptr
	if addr != nil {
		addrPtr = uintptr(unsafe.Pointer(addr))
	}
	r1, _, _ := d.procHelperCalcChecksum.Call(
		uintptr(unsafe.Pointer(&packet[0])),
		uintptr(len(packet)),
		addrPtr,
		uintptr(flags),
	)
	return r1 != 0
}

// Shutdown signals pending WinDivertRecv calls to unblock and terminate.
func (h *Handle) Shutdown(how uint32) error {
	r1, _, err := h.dll.procShutdown.Call(uintptr(h.raw), uintptr(how))
	if r1 == 0 {
		return err
	}
	return nil
}

// Close closes the WinDivert handle.
func (h *Handle) Close() error {
	if h == nil || h.raw == 0 || h.raw == windows.InvalidHandle {
		return nil
	}
	r1, _, err := h.dll.procClose.Call(uintptr(h.raw))
	h.raw = windows.InvalidHandle
	if r1 == 0 {
		return err
	}
	return nil
}

// SmokeTestDriver verifies WinDivert.dll and WinDivert64.sys load cleanly with admin privileges
// using a zero-overhead filter ("false") and closes immediately.
func SmokeTestDriver(dllPath string) error {
	dll, err := LoadDLL(dllPath)
	if err != nil {
		return err
	}
	h, err := dll.Open("false", LayerNetwork, 0, FlagSniff|FlagRecvOnly)
	if err != nil {
		return fmt.Errorf("WinDivert 驱动初始化失败（请确认以管理员身份运行且 WinDivert64.sys 位于同目录）: %w", err)
	}
	_ = h.Shutdown(ShutdownBoth)
	_ = h.Close()
	return nil
}
