package divert

import (
	"encoding/binary"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	tcpTableOwnerPIDConnections = 4 // TCP_TABLE_OWNER_PID_CONNECTIONS
	udpTableOwnerPID            = 1 // UDP_TABLE_OWNER_PID
)

var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable = modIphlpapi.NewProc("GetExtendedUdpTable")
)

type socketKey struct {
	proto     uint8
	localPort uint16
}

// EndpointTable maps (protocol, localPort) -> owning PID from SOCKET events
// with synchronous IP Helper table fallback to eliminate first-packet race conditions.
type EndpointTable struct {
	mu   sync.RWMutex
	pids map[socketKey]uint32
}

// NewEndpointTable creates an empty EndpointTable.
func NewEndpointTable() *EndpointTable {
	return &EndpointTable{
		pids: make(map[socketKey]uint32, 256),
	}
}

// Set records a (proto, localPort) -> PID mapping.
func (t *EndpointTable) Set(proto uint8, localPort uint16, pid uint32) {
	if localPort == 0 || pid == 0 {
		return
	}
	t.mu.Lock()
	t.pids[socketKey{proto: proto, localPort: localPort}] = pid
	t.mu.Unlock()
}

// Delete removes a closed socket mapping.
func (t *EndpointTable) Delete(proto uint8, localPort uint16) {
	if localPort == 0 {
		return
	}
	t.mu.Lock()
	delete(t.pids, socketKey{proto: proto, localPort: localPort})
	t.mu.Unlock()
}

// Clear empties the cached socket map.
func (t *EndpointTable) Clear() {
	t.mu.Lock()
	t.pids = make(map[socketKey]uint32, 256)
	t.mu.Unlock()
}

// ResolvePID looks up the owning PID in cache first; on miss, synchronously queries
// Windows GetExtendedTcpTable / GetExtendedUdpTable (IPv4 + IPv6) to eliminate SOCKET vs NETWORK races.
func (t *EndpointTable) ResolvePID(proto uint8, localPort uint16) (uint32, bool) {
	return t.ResolvePIDForFamily(proto, false, localPort)
}

// ResolvePIDForFamily resolves owning PID preferring the packet's address family (IPv4 or IPv6)
// and falling back to the alternate family for dual-stack sockets.
func (t *EndpointTable) ResolvePIDForFamily(proto uint8, isV6 bool, localPort uint16) (uint32, bool) {
	if localPort == 0 {
		return 0, false
	}
	key := socketKey{proto: proto, localPort: localPort}

	t.mu.RLock()
	pid, ok := t.pids[key]
	t.mu.RUnlock()
	if ok {
		return pid, true
	}

	// Synchronous fallback lookup for first-packet race conditions (IPv4 + IPv6)
	if pid, found := lookupOSOwnerPID(proto, isV6, localPort); found {
		t.Set(proto, localPort, pid)
		return pid, true
	}
	return 0, false
}

// SeedFromOS preloads active IPv4 and IPv6 TCP/UDP socket mappings from Windows tables.
func (t *EndpointTable) SeedFromOS() {
	for k, pid := range snapshotTCPTable() {
		t.Set(k.proto, k.localPort, pid)
	}
	for k, pid := range snapshotTCP6Table() {
		t.Set(k.proto, k.localPort, pid)
	}
	for k, pid := range snapshotUDPTable() {
		t.Set(k.proto, k.localPort, pid)
	}
	for k, pid := range snapshotUDP6Table() {
		t.Set(k.proto, k.localPort, pid)
	}
}

func lookupOSOwnerPID(proto uint8, isV6 bool, localPort uint16) (uint32, bool) {
	key := socketKey{proto: proto, localPort: localPort}
	switch proto {
	case ProtoTCP:
		if isV6 {
			if pid, ok := snapshotTCP6Table()[key]; ok {
				return pid, true
			}
			pid, ok := snapshotTCPTable()[key]
			return pid, ok
		}
		if pid, ok := snapshotTCPTable()[key]; ok {
			return pid, true
		}
		pid, ok := snapshotTCP6Table()[key]
		return pid, ok
	case ProtoUDP:
		if isV6 {
			if pid, ok := snapshotUDP6Table()[key]; ok {
				return pid, true
			}
			pid, ok := snapshotUDPTable()[key]
			return pid, ok
		}
		if pid, ok := snapshotUDPTable()[key]; ok {
			return pid, true
		}
		pid, ok := snapshotUDP6Table()[key]
		return pid, ok
	default:
		return 0, false
	}
}

type mibTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

type mibTCP6RowOwnerPID struct {
	LocalAddr     [16]byte
	LocalScopeId  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeId uint32
	RemotePort    uint32
	State         uint32
	OwningPid     uint32
}

type mibUDPRowOwnerPID struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPid uint32
}

type mibUDP6RowOwnerPID struct {
	LocalAddr    [16]byte
	LocalScopeId uint32
	LocalPort    uint32
	OwningPid    uint32
}

func ntohPort(dw uint32) uint16 {
	var b [2]byte
	b[0] = byte(dw & 0xFF)
	b[1] = byte((dw >> 8) & 0xFF)
	return binary.BigEndian.Uint16(b[:])
}

func snapshotTCPTable() map[socketKey]uint32 {
	out := make(map[socketKey]uint32)
	var size uint32
	r1, _, _ := procGetExtendedTcpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET),
		uintptr(tcpTableOwnerPIDConnections),
		0,
	)
	if r1 != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size < 4 {
		return out
	}

	buf := make([]byte, size)
	r1, _, _ = procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET),
		uintptr(tcpTableOwnerPIDConnections),
		0,
	)
	if r1 != 0 {
		return out
	}

	numEntries := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := uint32(unsafe.Sizeof(mibTCPRowOwnerPID{}))
	if uint32(len(buf)) < 4+numEntries*rowSize {
		return out
	}
	rows := unsafe.Slice((*mibTCPRowOwnerPID)(unsafe.Pointer(&buf[4])), numEntries)
	for _, row := range rows {
		p := ntohPort(row.LocalPort)
		if p != 0 && row.OwningPid != 0 {
			out[socketKey{proto: ProtoTCP, localPort: p}] = row.OwningPid
		}
	}
	return out
}

func snapshotUDPTable() map[socketKey]uint32 {
	out := make(map[socketKey]uint32)
	var size uint32
	r1, _, _ := procGetExtendedUdpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET),
		uintptr(udpTableOwnerPID),
		0,
	)
	if r1 != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size < 4 {
		return out
	}

	buf := make([]byte, size)
	r1, _, _ = procGetExtendedUdpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET),
		uintptr(udpTableOwnerPID),
		0,
	)
	if r1 != 0 {
		return out
	}

	numEntries := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := uint32(unsafe.Sizeof(mibUDPRowOwnerPID{}))
	if uint32(len(buf)) < 4+numEntries*rowSize {
		return out
	}
	rows := unsafe.Slice((*mibUDPRowOwnerPID)(unsafe.Pointer(&buf[4])), numEntries)
	for _, row := range rows {
		p := ntohPort(row.LocalPort)
		if p != 0 && row.OwningPid != 0 {
			out[socketKey{proto: ProtoUDP, localPort: p}] = row.OwningPid
		}
	}
	return out
}

func snapshotTCP6Table() map[socketKey]uint32 {
	out := make(map[socketKey]uint32)
	var size uint32
	r1, _, _ := procGetExtendedTcpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET6),
		uintptr(tcpTableOwnerPIDConnections),
		0,
	)
	if r1 != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size < 4 {
		return out
	}

	buf := make([]byte, size)
	r1, _, _ = procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET6),
		uintptr(tcpTableOwnerPIDConnections),
		0,
	)
	if r1 != 0 {
		return out
	}

	numEntries := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := uint32(unsafe.Sizeof(mibTCP6RowOwnerPID{}))
	if uint32(len(buf)) < 4+numEntries*rowSize {
		return out
	}
	rows := unsafe.Slice((*mibTCP6RowOwnerPID)(unsafe.Pointer(&buf[4])), numEntries)
	for _, row := range rows {
		p := ntohPort(row.LocalPort)
		if p != 0 && row.OwningPid != 0 {
			out[socketKey{proto: ProtoTCP, localPort: p}] = row.OwningPid
		}
	}
	return out
}

func snapshotUDP6Table() map[socketKey]uint32 {
	out := make(map[socketKey]uint32)
	var size uint32
	r1, _, _ := procGetExtendedUdpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET6),
		uintptr(udpTableOwnerPID),
		0,
	)
	if r1 != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size < 4 {
		return out
	}

	buf := make([]byte, size)
	r1, _, _ = procGetExtendedUdpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(windows.AF_INET6),
		uintptr(udpTableOwnerPID),
		0,
	)
	if r1 != 0 {
		return out
	}

	numEntries := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := uint32(unsafe.Sizeof(mibUDP6RowOwnerPID{}))
	if uint32(len(buf)) < 4+numEntries*rowSize {
		return out
	}
	rows := unsafe.Slice((*mibUDP6RowOwnerPID)(unsafe.Pointer(&buf[4])), numEntries)
	for _, row := range rows {
		p := ntohPort(row.LocalPort)
		if p != 0 && row.OwningPid != 0 {
			out[socketKey{proto: ProtoUDP, localPort: p}] = row.OwningPid
		}
	}
	return out
}
