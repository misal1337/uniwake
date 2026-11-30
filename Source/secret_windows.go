package main

import (
	"encoding/base64"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows the key is protected with DPAPI for the current user, and the blob is kept in the
// settings file: only this Windows account on this PC can turn it back into the key.

var entropy = []byte("UniFi Wake API key") // unchanged since the first version, so saved keys still open

func saveSecret(c *Config, key string) error {
	in := windows.DataBlob{Size: uint32(len(key)), Data: unsafe.SliceData([]byte(key))}
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: unsafe.SliceData(entropy)}
	var out windows.DataBlob
	const uiForbidden = 0x1
	if err := windows.CryptProtectData(&in, windows.StringToUTF16Ptr("Uniwake"), &ent, 0, nil, uiForbidden, &out); err != nil {
		return err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	c.KeyBlob = base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size))
	c.KeyStore = "dpapi"
	return nil
}

func loadSecret(c *Config) (string, error) {
	if c.KeyStore != "dpapi" || c.KeyBlob == "" {
		return "", errNoKey
	}
	b, err := base64.StdEncoding.DecodeString(c.KeyBlob)
	if err != nil || len(b) == 0 {
		return "", errors.New("the saved key is damaged: enter it again")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: unsafe.SliceData(entropy)}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &ent, 0, nil, 0x1, &out); err != nil {
		return "", errors.New("the saved key can't be decrypted on this account: enter it again")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}

func clearSecret(c *Config) { c.KeyBlob = "" }
