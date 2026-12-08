package network

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"net"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	ipUnicastIf = 31 // IP_UNICAST_IF socket option for IPPROTO_IP
)

type defaultRouteInfo struct {
	gateway string
	metric  uint32
}

// ListPhysicalAdapters enumerates all active physical Ethernet/Wi-Fi adapters with valid default routes.
func ListPhysicalAdapters() ([]PhysicalAdapter, error) {
	defaultRoutes, err := readIPv4DefaultRoutes()
	if err != nil {
		defaultRoutes = map[uint32]defaultRouteInfo{}
	}
	pnpMap, charMap := readAdapterRegistryMetadata()

	size := uint32(16384)
	var buf []byte
	var addrs *windows.IpAdapterAddresses
	flags := uint32(windows.GAA_FLAG_INCLUDE_GATEWAYS | windows.GAA_FLAG_INCLUDE_PREFIX)
	var addressesErr error

	for attempt := 0; attempt < 4; attempt++ {
		buf = make([]byte, size)
		addrs = (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		addressesErr = windows.GetAdaptersAddresses(windows.AF_INET, flags, 0, addrs, &size)
		if addressesErr == nil || !errors.Is(addressesErr, windows.ERROR_BUFFER_OVERFLOW) {
			break
		}
	}
	if addressesErr != nil {
		return nil, fmt.Errorf("GetAdaptersAddresses failed: %w", addressesErr)
	}

	var candidates []AdapterCandidate
	for cur := addrs; cur != nil; cur = cur.Next {
		guid := strings.ToUpper(windows.BytePtrToString(cur.AdapterName))
		friendly := windows.UTF16PtrToString(cur.FriendlyName)
		desc := windows.UTF16PtrToString(cur.Description)
		ipv4 := extractFirstIPv4(cur.FirstUnicastAddress)
		gw := extractFirstGatewayIPv4(cur.FirstGatewayAddress)

		rt, hasDefaultRoute := defaultRoutes[cur.IfIndex]
		if gw == "" && hasDefaultRoute {
			gw = rt.gateway
		}
		charVal, hasChar := charMap[guid]

		candidates = append(candidates, AdapterCandidate{
			FriendlyName:       friendly,
			Description:        desc,
			AdapterGUID:        guid,
			IfIndex:            cur.IfIndex,
			IfType:             cur.IfType,
			OperUp:             cur.OperStatus == windows.IfOperStatusUp,
			IPv4:               ipv4,
			Gateway:            gw,
			HasDefaultRoute:    hasDefaultRoute,
			RouteMetric:        rt.metric,
			InterfaceMetric:    cur.Ipv4Metric,
			PnPInstanceID:      pnpMap[guid],
			Characteristics:    charVal,
			HasCharacteristics: hasChar,
		})
	}

	return SelectPhysicalAdapters(candidates), nil
}

// DetectBestPhysicalAdapter picks either the specified manual physical adapter or the best auto-detected one.
func DetectBestPhysicalAdapter(manualFriendlyName string) (PhysicalAdapter, error) {
	adapters, err := ListPhysicalAdapters()
	if err != nil {
		return PhysicalAdapter{}, err
	}
	if len(adapters) == 0 {
		return PhysicalAdapter{}, errors.New("未检测到可用的物理有线或 Wi-Fi 网卡")
	}

	target := strings.TrimSpace(manualFriendlyName)
	if target != "" {
		for _, a := range adapters {
			if strings.EqualFold(a.FriendlyName, target) {
				return a, nil
			}
		}
		return PhysicalAdapter{}, fmt.Errorf("指定的物理网卡 %q 当前不可用或未连接默认网关", target)
	}
	return adapters[0], nil
}

// DialerForInterface returns a net.Dialer bound directly to the given physical interface index
// via IP_UNICAST_IF (big-endian network byte order) and equipped with a PreferGo DNS resolver
// querying public DNS directly over the same interface, bypassing Windows dnscache and third-party FakeIPs.
func DialerForInterface(ifIndex uint32, timeout time.Duration) *net.Dialer {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	baseDialer := &net.Dialer{
		Timeout: timeout,
		Control: func(network, address string, c syscall.RawConn) error {
			if ifIndex == 0 || strings.HasPrefix(network, "tcp6") || strings.HasPrefix(network, "udp6") {
				return nil
			}
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				// Windows IP_UNICAST_IF expects interface index in network byte order (big-endian).
				beIdx := int(bits.ReverseBytes32(ifIndex))
				sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIf, beIdx)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}

	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dnsProto := "udp4"
			if strings.HasPrefix(network, "tcp") {
				dnsProto = "tcp4"
			}
			conn, err := baseDialer.DialContext(ctx, dnsProto, "223.5.5.5:53")
			if err == nil {
				return conn, nil
			}
			return baseDialer.DialContext(ctx, dnsProto, "119.29.29.29:53")
		},
	}

	return &net.Dialer{
		Timeout:  timeout,
		Control:  baseDialer.Control,
		Resolver: resolver,
	}
}

// SystemProxyURL reads the current Windows per-user system HTTP/SOCKS proxy setting if enabled.
func SystemProxyURL() (*url.URL, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		enabled, _, errEn := k.GetIntegerValue("ProxyEnable")
		server, _, errSv := k.GetStringValue("ProxyServer")
		if errEn == nil && enabled == 1 && errSv == nil && strings.TrimSpace(server) != "" {
			return parseWindowsProxyServer(server)
		}
	}
	return nil, nil
}

func parseWindowsProxyServer(server string) (*url.URL, error) {
	s := strings.TrimSpace(server)
	if s == "" {
		return nil, nil
	}
	// Handle per-protocol syntax like "http=127.0.0.1:7890;https=127.0.0.1:7890;socks=127.0.0.1:7891"
	if strings.Contains(s, "=") {
		parts := strings.Split(s, ";")
		var picked string
		for _, p := range parts {
			kv := strings.SplitN(strings.TrimSpace(p), "=", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(kv[0]))
			v := strings.TrimSpace(kv[1])
			if k == "https" || k == "http" {
				picked = "http://" + v
				break
			}
			if k == "socks" && picked == "" {
				picked = "socks5://" + v
			}
		}
		if picked == "" {
			return nil, nil
		}
		return url.Parse(picked)
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	return url.Parse(s)
}

func readIPv4DefaultRoutes() (map[uint32]defaultRouteInfo, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &table); err != nil {
		return nil, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))

	out := make(map[uint32]defaultRouteInfo)
	for _, row := range table.Rows() {
		if row.DestinationPrefix.PrefixLength != 0 {
			continue
		}
		gw := rawSockaddrToIPv4(&row.NextHop)
		if gw == "" || gw == "0.0.0.0" {
			continue
		}
		prev, exists := out[row.InterfaceIndex]
		if !exists || row.Metric < prev.metric {
			out[row.InterfaceIndex] = defaultRouteInfo{
				gateway: gw,
				metric:  row.Metric,
			}
		}
	}
	return out, nil
}

func rawSockaddrToIPv4(raw *windows.RawSockaddrInet) string {
	if raw == nil || raw.Family != windows.AF_INET {
		return ""
	}
	sa4 := (*windows.RawSockaddrInet4)(unsafe.Pointer(raw))
	ip := net.IPv4(sa4.Addr[0], sa4.Addr[1], sa4.Addr[2], sa4.Addr[3])
	return ip.String()
}

func extractFirstIPv4(first *windows.IpAdapterUnicastAddress) string {
	for u := first; u != nil; u = u.Next {
		if u.Address.Sockaddr == nil {
			continue
		}
		if u.Address.Sockaddr.Addr.Family == windows.AF_INET {
			sa4 := (*windows.RawSockaddrInet4)(unsafe.Pointer(u.Address.Sockaddr))
			ip := net.IPv4(sa4.Addr[0], sa4.Addr[1], sa4.Addr[2], sa4.Addr[3]).String()
			if IsValidUnicastIPv4(ip) {
				return ip
			}
		}
	}
	return ""
}

func extractFirstGatewayIPv4(first *windows.IpAdapterGatewayAddress) string {
	for g := first; g != nil; g = g.Next {
		if g.Address.Sockaddr == nil {
			continue
		}
		if g.Address.Sockaddr.Addr.Family == windows.AF_INET {
			sa4 := (*windows.RawSockaddrInet4)(unsafe.Pointer(g.Address.Sockaddr))
			ip := net.IPv4(sa4.Addr[0], sa4.Addr[1], sa4.Addr[2], sa4.Addr[3]).String()
			if IsValidUnicastIPv4(ip) {
				return ip
			}
		}
	}
	return ""
}

func readAdapterRegistryMetadata() (pnpMap map[string]string, charMap map[string]uint32) {
	pnpMap = make(map[string]string)
	charMap = make(map[string]uint32)

	// 1. PnPInstanceID per adapter GUID
	const netRoot = `SYSTEM\CurrentControlSet\Control\Network\{4D36E972-E325-11CE-BFC1-08002BE10318}`
	if rootKey, err := registry.OpenKey(registry.LOCAL_MACHINE, netRoot, registry.ENUMERATE_SUB_KEYS); err == nil {
		if subKeys, err := rootKey.ReadSubKeyNames(-1); err == nil {
			for _, guid := range subKeys {
				connKey, err := registry.OpenKey(rootKey, guid+`\Connection`, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				if pnp, _, err := connKey.GetStringValue("PnPInstanceID"); err == nil && pnp != "" {
					pnpMap[strings.ToUpper(guid)] = pnp
				}
				connKey.Close()
			}
		}
		rootKey.Close()
	}

	// 2. NDIS Characteristics per adapter NetCfgInstanceId
	const classRoot = `SYSTEM\CurrentControlSet\Control\Class\{4d36e972-e325-11ce-bfc1-08002be10318}`
	if clsKey, err := registry.OpenKey(registry.LOCAL_MACHINE, classRoot, registry.ENUMERATE_SUB_KEYS); err == nil {
		if subKeys, err := clsKey.ReadSubKeyNames(-1); err == nil {
			for _, sub := range subKeys {
				if len(sub) != 4 {
					continue
				}
				k, err := registry.OpenKey(clsKey, sub, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				guid, _, errGUID := k.GetStringValue("NetCfgInstanceId")
				ch, _, errCh := k.GetIntegerValue("Characteristics")
				if errGUID == nil && errCh == nil && guid != "" {
					charMap[strings.ToUpper(guid)] = uint32(ch)
				}
				k.Close()
			}
		}
		clsKey.Close()
	}

	_ = binary.BigEndian
	return pnpMap, charMap
}
