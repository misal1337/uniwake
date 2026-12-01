package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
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
func rdpConnect(e RDPEntry, pass string) error {
	if e.User != "" && pass != "" {
		pw := utf16.Encode([]rune(pass))
		blob := unsafe.Slice((*byte)(unsafe.Pointer(&pw[0])), len(pw)*2)
		c := credential{
			Type:               credTypeDomainPassword,
			TargetName:         windows.StringToUTF16Ptr("TERMSRV/" + e.Host),
			Comment:            windows.StringToUTF16Ptr("Saved by Uniwake"),
			CredentialBlobSize: uint32(len(blob)),
			CredentialBlob:     &blob[0],
			Persist:            credPersistLocal,
			UserName:           windows.StringToUTF16Ptr(e.User),
		}
		r, _, err := procCredWrite.Call(uintptr(unsafe.Pointer(&c)), 0)
		for i := range pw {
			pw[i] = 0
		}
		if r == 0 {
			return errors.New("Windows wouldn't save the login for Remote Desktop: " + err.Error())
		}
	}
	mstsc := filepath.Join(os.Getenv("SystemRoot"), "System32", "mstsc.exe")
	if _, err := os.Stat(mstsc); err != nil {
		return errors.New("Remote Desktop Connection (mstsc.exe) isn't on this PC")
	}
	return exec.Command(mstsc, "/v:"+e.address()).Start()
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
