//go:build windows

package suite

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Installed returns the apps of the series that are installed, with their
// version, from the list of programs of Windows.
func Installed() map[string]string {
	found := map[string]string{}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall`,
		registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil {
		return found
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	apps := map[string]bool{}
	for _, a := range Apps {
		apps[a.Name] = true
	}
	for _, sub := range names {
		sk, err := registry.OpenKey(k, sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, _ := sk.GetStringValue("DisplayName")
		publisher, _, _ := sk.GetStringValue("Publisher")
		version, _, _ := sk.GetStringValue("DisplayVersion")
		sk.Close()
		if apps[name] && publisher == Publisher {
			found[name] = version
		}
	}
	return found
}

// WorkFolder makes a new folder for the downloads, in the temporary folder
// of Windows: install4win runs as administrator and so do the installers,
// and there a program without those rights cannot change the files of
// another. The folders of earlier runs are removed.
func WorkFolder() (string, error) {
	root, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return "", err
	}
	temp := filepath.Join(root, "Temp")
	if old, err := filepath.Glob(filepath.Join(temp, "install4win-*")); err == nil {
		for _, dir := range old {
			os.RemoveAll(dir)
		}
	}
	return os.MkdirTemp(temp, "install4win-")
}

// Install downloads the latest release of an app, checks it and installs
// it without questions. It returns the version that was installed.
func (c *Client) Install(ctx context.Context, name, dir string, progress func(done, total int64)) (string, error) {
	rel, err := c.Latest(ctx, name)
	if err != nil {
		return "", err
	}
	path, err := c.Download(ctx, rel, dir, progress)
	if err != nil {
		return "", err
	}
	if signer, err := Signer(path); err != nil {
		return "", fmt.Errorf("%s: the signature is not valid: %w", rel.MsiName, err)
	} else if signer != Publisher {
		return "", fmt.Errorf("%s is signed by %q, not by %s", rel.MsiName, signer, Publisher)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	log := filepath.Join(dir, name+".log")
	// Not stopped with ctx: an installer that is killed halfway leaves a
	// half installed app.
	cmd := exec.Command(filepath.Join(system, "msiexec.exe"), "/i", path, "/qn", "/norestart", "/l*v", log)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			switch exit.ExitCode() {
			case 3010, 1641: // done, Windows wants a restart
				return rel.Version, nil
			case 1638:
				return "", errors.New("a newer version is installed already")
			}
			return "", fmt.Errorf("the installer stopped with code %d, see %s", exit.ExitCode(), log)
		}
		return "", err
	}
	return rel.Version, nil
}

// Signer checks the signature of a file and returns the name of the
// signer. The certificates are checked for withdrawal too: install4win
// has the network for the downloads anyway.
func Signer(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: p}
	data := windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_WHOLECHAIN,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
	}
	action := windows.WINTRUST_ACTION_GENERIC_VERIFY_V2
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &action, &data)
	name := ""
	if err == nil {
		name = signerName(data.StateData)
	}
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(windows.InvalidHWND, &action, &data)
	switch {
	case err != nil:
		return "", err
	case name == "":
		return "", errors.New("the signature has no name")
	}
	return strings.TrimSpace(name), nil
}

var (
	wintrust       = windows.NewLazySystemDLL("wintrust.dll")
	procProvData   = wintrust.NewProc("WTHelperProvDataFromStateData")
	procProvSigner = wintrust.NewProc("WTHelperGetProvSignerFromChain")
	procProvCert   = wintrust.NewProc("WTHelperGetProvCertFromChain")
)

// providerCert is the start of CRYPT_PROVIDER_CERT.
type providerCert struct {
	size uint32
	cert *windows.CertContext
}

// signerName returns the name on the certificate that signed, from what
// Windows kept of a check.
func signerName(state windows.Handle) string {
	if procProvData.Find() != nil || procProvSigner.Find() != nil || procProvCert.Find() != nil {
		return ""
	}
	data, _, _ := procProvData.Call(uintptr(state))
	if data == 0 {
		return ""
	}
	sgnr, _, _ := procProvSigner.Call(data, 0, 0, 0) // the first signer, not a counter signer
	if sgnr == 0 {
		return ""
	}
	found, _, _ := procProvCert.Call(sgnr, 0) // its own certificate
	if found == 0 {
		return ""
	}
	// The cast keeps go vet quiet: the memory is of Windows.
	pc := *(**providerCert)(unsafe.Pointer(&found))
	if pc.cert == nil {
		return ""
	}
	var buf [256]uint16
	n := windows.CertGetNameString(pc.cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &buf[0], uint32(len(buf)))
	if n <= 1 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
