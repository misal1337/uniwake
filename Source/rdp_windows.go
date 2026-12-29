package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const rdpSupported = true

var rdpEntropy = []byte("Uniwake Remote Desktop password")

func protectRDP(pass string) (string, error) {
	in := windows.DataBlob{Size: uint32(len(pass)), Data: unsafe.SliceData([]byte(pass))}
	ent := windows.DataBlob{Size: uint32(len(rdpEntropy)), Data: unsafe.SliceData(rdpEntropy)}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, windows.StringToUTF16Ptr("Uniwake"), &ent, 0, nil, 0x1, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size)), nil
}

func unprotectRDP(blob string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(blob)
	if err != nil || len(b) == 0 {
		return "", errors.New("the saved password is damaged: enter it again with Edit")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	ent := windows.DataBlob{Size: uint32(len(rdpEntropy)), Data: unsafe.SliceData(rdpEntropy)}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &ent, 0, nil, 0x1, &out); err != nil {
		return "", errors.New("the saved password can't be decrypted on this account: enter it again with Edit")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}

// credential is CREDENTIALW.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

var (
	advapi32       = windows.NewLazySystemDLL("advapi32.dll")
	procCredWrite  = advapi32.NewProc("CredWriteW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
)

const (
	credTypeDomainPassword = 2 // what Remote Desktop Connection saves and reads for TERMSRV/<host>
	credPersistLocal       = 2
)

// rdpConnect saves the login where Remote Desktop Connection looks for it (Credential Manager,
// "TERMSRV/<host>", a credential only Windows' own sign-in code can read back), then starts it.
// Nothing secret is put on a command line or in a file.
func rdpConnect(_ Device, way int, ways []RDPEntry, pass string) error {
	e := ways[way]
	if err := prepareRDPLogin(e, pass); err != nil {
		return err
	}
	mstsc := filepath.Join(os.Getenv("SystemRoot"), "System32", "mstsc.exe")
	if _, err := os.Stat(mstsc); err != nil {
		return errors.New("Remote Desktop Connection (mstsc.exe) isn't on this PC")
	}
	return exec.Command(mstsc, "/v:"+e.address()).Start()
}

// prepareRDPLogin leaves Windows with this device's login and user name for its address: the saved
// password when Uniwake has one, an empty one for an account without a password (Blank); otherwise
// no other user's login, so Remote Desktop asks for this one.
func prepareRDPLogin(e RDPEntry, pass string) error {
	if e.User != "" && (pass != "" || e.Blank) {
		if e.Blank {
			pass = ""
		}
		pw := utf16.Encode([]rune(pass))
		c := credential{
			Type:       credTypeDomainPassword,
			TargetName: windows.StringToUTF16Ptr("TERMSRV/" + e.Host),
			Comment:    windows.StringToUTF16Ptr("Saved by Uniwake"),
			Persist:    credPersistLocal,
			UserName:   windows.StringToUTF16Ptr(e.User),
		}
		if len(pw) > 0 {
			blob := unsafe.Slice((*byte)(unsafe.Pointer(&pw[0])), len(pw)*2)
			c.CredentialBlobSize, c.CredentialBlob = uint32(len(blob)), &blob[0]
		}
		r, _, err := procCredWrite.Call(uintptr(unsafe.Pointer(&c)), 0)
		for i := range pw {
			pw[i] = 0
		}
		if r == 0 {
			return errors.New("Windows wouldn't save the login for Remote Desktop: " + err.Error())
		}
	} else if e.User != "" {
		dropOtherUsersLogin(e)
	}
	if e.User != "" {
		setRDPUserHint(e)
	}
	return nil
}

var (
	procCredRead = advapi32.NewProc("CredReadW")
	procCredFree = advapi32.NewProc("CredFree")
)

// rdpLoginUser is the user name of the login Windows keeps for TERMSRV/<host>, "" when there is none.
// Only the user name is read: a saved Remote Desktop password can't be read back by any app.
func rdpLoginUser(host string) string {
	var p *credential
	r, _, _ := procCredRead.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TERMSRV/"+host))), credTypeDomainPassword, 0, uintptr(unsafe.Pointer(&p)))
	if r == 0 || p == nil {
		return ""
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(p)))
	return windows.UTF16PtrToString(p.UserName)
}

// dropOtherUsersLogin is for a device without a password saved in Uniwake. Windows keeps one login per
// host name, port ignored, so when it holds another user's login (another PC behind the same address),
// Remote Desktop would send that user's password with this user's name and fail, a failed sign-in that
// counts towards the remote PC's lockout. Removing it gives a clean prompt for this PC instead.
func dropOtherUsersLogin(e RDPEntry) {
	if u := rdpLoginUser(e.Host); u != "" && !strings.EqualFold(u, e.User) {
		rdpForgetLogin(e.Host)
	}
}

// setRDPUserHint makes Remote Desktop Connection fill in this device's user name. It remembers the
// last user name per host name in HKCU\...\Terminal Server Client\Servers\<host>\UsernameHint, and
// both that and the saved login (TERMSRV/<host>) ignore the port. So two PCs behind one address
// (adarsha.example.com:204 and :205) share them: after a login to one, the other opened with the
// first one's user name, didn't use the login saved for it, and stopped at the sign-in prompt. The
// login is written before every connection; this puts the matching user name next to it. Both the
// host and host:port keys are set, whichever Remote Desktop reads.
func setRDPUserHint(e RDPEntry) {
	const servers = `Software\Microsoft\Terminal Server Client\Servers\`
	names := []string{e.Host}
	if a := e.address(); a != e.Host {
		names = append(names, a)
	}
	for _, n := range names {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, servers+n, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			continue
		}
		_ = k.SetStringValue("UsernameHint", e.User)
		k.Close()
	}
}

// openFileName is OPENFILENAMEW.
type openFileName struct {
	StructSize    uint32
	Owner         uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	Hook          uintptr
	TemplateName  *uint16
	Reserved      uintptr
	Reserved2     uint32
	FlagsEx       uint32
}

var (
	comdlg32         = windows.NewLazySystemDLL("comdlg32.dll")
	procGetSaveName  = comdlg32.NewProc("GetSaveFileNameW")
	procGetOpenName  = comdlg32.NewProc("GetOpenFileNameW")
	procCommDlgError = comdlg32.NewProc("CommDlgExtendedError")
	rdpOle32         = windows.NewLazySystemDLL("ole32.dll")
	procCoInit       = rdpOle32.NewProc("CoInitializeEx")
	procCoUninit     = rdpOle32.NewProc("CoUninitialize")
)

// rdpFileDialog asks where to save a Remote Desktop backup (save) or which one to restore, with
// Windows' own file dialog. ok is false when the user cancels. owner is the window it belongs to
// (0 for none); with an owner it must be called on that window's thread.
func rdpFileDialog(owner uintptr, save bool) (path string, ok bool, err error) {
	if owner == 0 {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	if hr, _, _ := procCoInit.Call(0, 2); int32(hr) >= 0 { // apartment-threaded
		defer procCoUninit.Call()
	}
	buf := make([]uint16, 1024)
	title := "Restore Remote Desktop logins"
	if save {
		copy(buf, utf16.Encode([]rune("Uniwake Remote Desktop"+rdpBackupExt)))
		title = "Back up Remote Desktop logins"
	}
	filter := utf16.Encode([]rune("Uniwake Remote Desktop backup (*" + rdpBackupExt + ")\x00*" + rdpBackupExt + "\x00All files (*.*)\x00*.*\x00\x00"))
	o := openFileName{
		Owner:   owner,
		Filter:  &filter[0],
		File:    &buf[0],
		MaxFile: uint32(len(buf)),
		Title:   windows.StringToUTF16Ptr(title),
		DefExt:  windows.StringToUTF16Ptr(rdpBackupExt[1:]),
		Flags:   0x80000 | 0x800 | 0x8, // explorer, path must exist, don't change the current folder
	}
	o.StructSize = uint32(unsafe.Sizeof(o))
	proc := procGetOpenName
	if save {
		proc = procGetSaveName
		o.Flags |= 0x2 // ask before replacing a file
	} else {
		o.Flags |= 0x1000 // the file must exist
	}
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&o))); r == 0 {
		if code, _, _ := procCommDlgError.Call(); code != 0 {
			return "", false, fmt.Errorf("Windows' file dialog failed (error 0x%X)", code)
		}
		return "", false, nil
	}
	return windows.UTF16ToString(buf), true, nil
}

// rdpForgetLogin removes the login Uniwake saved for that address from Credential Manager.
func rdpForgetLogin(host string) {
	if host == "" {
		return
	}
	_, _, _ = procCredDelete.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TERMSRV/"+host))), credTypeDomainPassword, 0)
}
