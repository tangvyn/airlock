// Package crypto provides Windows DPAPI secret protection and sensitive data masking helpers.
package crypto

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	protectedPrefix        = "dpapi:"
	cryptProtectUIForbidden = 0x1
)

var (
	modCrypt32           = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotect   = modCrypt32.NewProc("CryptUnprotectData")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(d []byte) dataBlob {
	if len(d) == 0 {
		return dataBlob{}
	}
	return dataBlob{
		cbData: uint32(len(d)),
		pbData: &d[0],
	}
}

func (b dataBlob) toBytes() []byte {
	if b.cbData == 0 || b.pbData == nil {
		return nil
	}
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

// Protect encrypts plaintext bytes for the current Windows user via DPAPI.
func Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	in := newBlob(plain)
	var out dataBlob
	r1, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("CryptProtectData failed: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.pbData)))
	return out.toBytes(), nil
}

// Unprotect decrypts DPAPI-encrypted bytes for the current Windows user.
func Unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	in := newBlob(cipher)
	var out dataBlob
	r1, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("CryptUnprotectData failed: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.pbData)))
	return out.toBytes(), nil
}

// IsProtected reports whether the stored string carries the DPAPI prefix.
func IsProtected(stored string) bool {
	return strings.HasPrefix(stored, protectedPrefix)
}

// ProtectString encrypts a non-empty string into a "dpapi:<base64>" payload.
func ProtectString(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	cipher, err := Protect([]byte(plain))
	if err != nil {
		return "", err
	}
	return protectedPrefix + base64.StdEncoding.EncodeToString(cipher), nil
}

// UnprotectString decrypts a "dpapi:<base64>" payload back to plaintext.
func UnprotectString(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !IsProtected(stored) {
		return "", errors.New("stored secret is not DPAPI-protected")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, protectedPrefix))
	if err != nil {
		return "", fmt.Errorf("invalid base64 DPAPI payload: %w", err)
	}
	plain, err := Unprotect(raw)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
