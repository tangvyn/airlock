package process

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// MSIXAppInfo describes an installed Microsoft Store / MSIX packaged desktop app.
type MSIXAppInfo struct {
	PackageFullName   string
	PackageFamilyName string
	PackageRoot       string
	PrimaryExePath    string // e.g. C:\Program Files\WindowsApps\OpenAI.Codex_...\app\ChatGPT.exe
	AliasPath         string // e.g. %LOCALAPPDATA%\Microsoft\WindowsApps\OpenAI.Codex_2p2nqsd0c76g0\chatgpt-desktop.exe
}

// ExecutableExists reports whether path points to a runnable executable or Windows App Execution Alias.
// It uses os.Stat first and falls back to os.Lstat because MSIX App Execution Aliases use
// IO_REPARSE_TAG_APPEXECLINK where os.Stat may fail.
func ExecutableExists(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	if info, err := os.Stat(trimmed); err == nil {
		return !info.IsDir()
	}
	if info, err := os.Lstat(trimmed); err == nil {
		return !info.IsDir()
	}
	return false
}

// ParseAppxManifest extracts the primary Application's relative Executable path and optional
// ExecutionAlias name from an AppxManifest.xml payload.
func ParseAppxManifest(data []byte) (primaryExecutable string, primaryAlias string, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	inPrimaryApp := false
	appDepth := 0

	for {
		tok, decErr := dec.Token()
		if decErr == io.EOF {
			break
		}
		if decErr != nil {
			return "", "", decErr
		}

		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "Application":
				if !inPrimaryApp && primaryExecutable == "" {
					inPrimaryApp = true
					appDepth = 1
					for _, attr := range el.Attr {
						if strings.EqualFold(attr.Name.Local, "Executable") {
							primaryExecutable = filepath.FromSlash(strings.TrimSpace(attr.Value))
							break
						}
					}
				} else if inPrimaryApp {
					appDepth++
				}
			case "ExecutionAlias":
				if inPrimaryApp && primaryAlias == "" {
					for _, attr := range el.Attr {
						if strings.EqualFold(attr.Name.Local, "Alias") {
							primaryAlias = strings.TrimSpace(attr.Value)
							break
						}
					}
				}
			default:
				if inPrimaryApp {
					appDepth++
				}
			}
		case xml.EndElement:
			if inPrimaryApp {
				appDepth--
				if el.Name.Local == "Application" && appDepth <= 0 {
					inPrimaryApp = false
					if primaryExecutable != "" {
						return primaryExecutable, primaryAlias, nil
					}
				}
			}
		}
	}

	if primaryExecutable == "" {
		return "", "", errors.New("AppxManifest.xml missing primary Application Executable")
	}
	return primaryExecutable, primaryAlias, nil
}

// DetectMSIXApp searches installed MSIX packages matching any exact package identity name
// (e.g. "OpenAI.Codex", "Claude") and returns the newest matching package info.
func DetectMSIXApp(packageNames []string) (MSIXAppInfo, bool) {
	if len(packageNames) == 0 {
		return MSIXAppInfo{}, false
	}
	targets := make(map[string]bool, len(packageNames))
	for _, n := range packageNames {
		if clean := strings.ToLower(strings.TrimSpace(n)); clean != "" {
			targets[clean] = true
		}
	}

	all := listInstalledMSIXApps()
	var best MSIXAppInfo
	var bestVersion string
	found := false

	for _, entry := range all {
		pkgName, version, _ := splitPackageFullName(entry.fullName)
		if !targets[strings.ToLower(pkgName)] {
			continue
		}
		info, ok := buildMSIXAppInfo(entry.fullName, entry.rootFolder)
		if !ok {
			continue
		}
		if !found || compareDottedVersion(version, bestVersion) > 0 {
			best = info
			bestVersion = version
			found = true
		}
	}
	return best, found
}

// ResolveMSIXPackageInfo resolves MSIX package metadata if exePath points to an App Execution Alias
// under %LOCALAPPDATA%\Microsoft\WindowsApps or an executable inside C:\Program Files\WindowsApps.
func ResolveMSIXPackageInfo(exePath string) (MSIXAppInfo, bool) {
	clean := strings.TrimSpace(exePath)
	if clean == "" {
		return MSIXAppInfo{}, false
	}
	cleanNorm := strings.ToLower(filepath.Clean(clean))

	isAliasLoc := strings.Contains(cleanNorm, `\microsoft\windowsapps\`)
	isPkgRootLoc := strings.Contains(cleanNorm, `\windowsapps\`) && !isAliasLoc
	if !isAliasLoc && !isPkgRootLoc {
		return MSIXAppInfo{}, false
	}

	baseName := strings.ToLower(filepath.Base(cleanNorm))
	all := listInstalledMSIXApps()
	for _, entry := range all {
		info, ok := buildMSIXAppInfo(entry.fullName, entry.rootFolder)
		if !ok {
			continue
		}
		if isPkgRootLoc && hasInstallDirPrefix(cleanNorm, normalizeDirPrefix(info.PackageRoot)) {
			return info, true
		}
		if isAliasLoc {
			if info.AliasPath != "" && strings.EqualFold(filepath.Clean(info.AliasPath), cleanNorm) {
				return info, true
			}
			// Match family folder + alias filename or root WindowsApps\<alias>
			parentBase := strings.ToLower(filepath.Base(filepath.Dir(cleanNorm)))
			aliasBase := strings.ToLower(filepath.Base(info.AliasPath))
			if aliasBase != "" && baseName == aliasBase {
				if parentBase == "windowsapps" || strings.EqualFold(parentBase, info.PackageFamilyName) {
					return info, true
				}
			}
		}
	}
	return MSIXAppInfo{}, false
}

type msixRegEntry struct {
	fullName   string
	rootFolder string
}

func listInstalledMSIXApps() []msixRegEntry {
	const subKey = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	seen := make(map[string]bool)
	var out []msixRegEntry

	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, subKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, err := k.ReadSubKeyNames(-1)
		k.Close()
		if err != nil {
			continue
		}
		for _, fullName := range names {
			norm := strings.ToLower(fullName)
			if seen[norm] {
				continue
			}
			pk, err := registry.OpenKey(root, subKey+`\`+fullName, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			pkgRoot, _, errVal := pk.GetStringValue("PackageRootFolder")
			pk.Close()
			if errVal != nil || strings.TrimSpace(pkgRoot) == "" {
				continue
			}
			seen[norm] = true
			out = append(out, msixRegEntry{
				fullName:   fullName,
				rootFolder: filepath.Clean(pkgRoot),
			})
		}
	}
	return out
}

func buildMSIXAppInfo(fullName, rootFolder string) (MSIXAppInfo, bool) {
	manifestPath := filepath.Join(rootFolder, "AppxManifest.xml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return MSIXAppInfo{}, false
	}
	relExe, aliasName, err := ParseAppxManifest(data)
	if err != nil || relExe == "" {
		return MSIXAppInfo{}, false
	}

	primaryExe := filepath.Join(rootFolder, relExe)
	if !ExecutableExists(primaryExe) {
		return MSIXAppInfo{}, false
	}

	pkgName, _, publisherID := splitPackageFullName(fullName)
	familyName := ""
	if pkgName != "" && publisherID != "" {
		familyName = pkgName + "_" + publisherID
	}

	aliasPath := ""
	if aliasName != "" {
		localApp := os.Getenv("LOCALAPPDATA")
		if localApp != "" {
			var candidates []string
			if familyName != "" {
				candidates = append(candidates, filepath.Join(localApp, "Microsoft", "WindowsApps", familyName, aliasName))
			}
			candidates = append(candidates, filepath.Join(localApp, "Microsoft", "WindowsApps", aliasName))
			for _, c := range candidates {
				if ExecutableExists(c) {
					aliasPath = c
					break
				}
			}
		}
	}

	return MSIXAppInfo{
		PackageFullName:   fullName,
		PackageFamilyName: familyName,
		PackageRoot:       rootFolder,
		PrimaryExePath:    primaryExe,
		AliasPath:         aliasPath,
	}, true
}

func splitPackageFullName(fullName string) (name, version, publisherID string) {
	first := strings.IndexByte(fullName, '_')
	if first <= 0 {
		return fullName, "", ""
	}
	name = fullName[:first]
	rest := fullName[first+1:]
	if second := strings.IndexByte(rest, '_'); second > 0 {
		version = rest[:second]
	}
	if last := strings.LastIndex(fullName, "__"); last >= 0 && last+2 < len(fullName) {
		publisherID = fullName[last+2:]
	}
	return name, version, publisherID
}

func compareDottedVersion(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}
