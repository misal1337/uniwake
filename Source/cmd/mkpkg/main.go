// mkpkg packages the built binaries without needing dpkg, lipo or a Mac:
//
//	mkpkg deb <arch> <binary> <version> <icon dir> <out.deb>
//	mkpkg mac <amd64 binary> <arm64 binary> <version> <AppIcon.icns> <out.zip>
//
// The .deb is a plain ar archive with control.tar.gz and data.tar.gz. The Mac app is a universal
// binary (a fat Mach-O made from the two Go builds) inside "Uniwake.app", zipped with Unix
// permissions kept.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "deb":
		if len(os.Args) != 7 {
			usage()
		}
		must(makeDeb(os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6]))
	case "mac":
		if len(os.Args) != 7 {
			usage()
		}
		must(makeMac(os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6]))
	case "apk":
		if len(os.Args) != 6 {
			usage()
		}
		must(makeAPK(os.Args[2], os.Args[3], os.Args[4], os.Args[5]))
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: mkpkg deb <arch> <binary> <version> <icon dir> <out.deb>\n       mkpkg mac <amd64> <arm64> <version> <AppIcon.icns> <out.zip>\n       mkpkg apk <resources.apk> <classes.dex> <lib dir> <out.apk>")
	os.Exit(2)
}

// makeAPK adds the compiled Java (classes.dex) and the core for each ABI (<lib dir>/<abi>/
// libuniwake.so) to the package aapt2 made from the manifest and resources. Entries from aapt2 are
// copied as they are (resources.arsc must stay uncompressed); zipalign and apksigner run after.
func makeAPK(resAPK, dex, libDir, out string) error {
	zr, err := zip.OpenReader(resAPK)
	if err != nil {
		return err
	}
	defer zr.Close()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range zr.File {
		if err := zw.Copy(f); err != nil {
			return err
		}
	}
	add := func(name, src string) error {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if err := add("classes.dex", dex); err != nil {
		return err
	}
	abis, err := os.ReadDir(libDir)
	if err != nil {
		return err
	}
	for _, a := range abis {
		if a.IsDir() {
			libs, err := filepath.Glob(filepath.Join(libDir, a.Name(), "*.so"))
			if err != nil {
				return err
			}
			for _, l := range libs {
				if err := add("lib/"+a.Name()+"/"+filepath.Base(l), l); err != nil {
					return err
				}
			}
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, b.Bytes(), 0o644)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Files are stamped with a fixed time so rebuilding the same code gives the same package.
var stamp = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

type file struct {
	path string // inside the package, no leading slash
	mode int64
	data []byte
}

func tarGz(files []file) ([]byte, error) {
	var buf bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	tw := tar.NewWriter(gz)
	dirs := map[string]bool{}
	var dirList []string
	for _, f := range files {
		for d := path.Dir(f.path); d != "." && d != "/"; d = path.Dir(d) {
			if !dirs[d] {
				dirs[d] = true
				dirList = append(dirList, d)
			}
		}
	}
	sort.Strings(dirList)
	hdr := func(h *tar.Header) error {
		h.ModTime, h.Uname, h.Gname, h.Format = stamp, "root", "root", tar.FormatGNU
		return tw.WriteHeader(h)
	}
	for _, d := range dirList {
		if err := hdr(&tar.Header{Name: "./" + d + "/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		if err := hdr(&tar.Header{Name: "./" + f.path, Mode: f.mode, Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const desktopEntry = `[Desktop Entry]
Type=Application
Name=Uniwake
GenericName=Wake-on-LAN
Comment=Wake wired PCs on your UniFi sites from anywhere
Exec=uniwake
Icon=uniwake
Terminal=false
Categories=Network;Utility;
Keywords=wol;wake;unifi;ubiquiti;
StartupNotify=false
`

const copyright = `Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: Uniwake

Files: *
Copyright: 2026 misal1337
License: MIT
 Permission is hereby granted, free of charge, to any person obtaining a copy of this software and
 associated documentation files (the "Software"), to deal in the Software without restriction,
 including without limitation the rights to use, copy, modify, merge, publish, distribute,
 sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is
 furnished to do so, subject to the following conditions:
 .
 The above copyright notice and this permission notice shall be included in all copies or
 substantial portions of the Software.
 .
 THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED.
`

func makeDeb(arch, bin, version, iconDir, out string) error {
	exe, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	files := []file{
		{"usr/bin/uniwake", 0o755, exe},
		{"usr/share/applications/uniwake.desktop", 0o644, []byte(desktopEntry)},
		{"usr/share/doc/uniwake/copyright", 0o644, []byte(copyright)},
	}
	for _, s := range []int{16, 24, 32, 48, 64, 128, 256, 512} {
		p, err := os.ReadFile(filepath.Join(iconDir, fmt.Sprintf("%d.png", s)))
		if err != nil {
			return err
		}
		files = append(files, file{fmt.Sprintf("usr/share/icons/hicolor/%dx%d/apps/uniwake.png", s, s), 0o644, p})
	}
	var size int
	var sums strings.Builder
	for _, f := range files {
		size += len(f.data)
		fmt.Fprintf(&sums, "%x  %s\n", md5.Sum(f.data), f.path)
	}
	data, err := tarGz(files)
	if err != nil {
		return err
	}
	control := fmt.Sprintf(`Package: uniwake
Version: %s
Architecture: %s
Maintainer: misal1337 <misal1337@users.noreply.github.com>
Installed-Size: %d
Recommends: libsecret-tools, xdg-utils
Suggests: chromium | google-chrome-stable | microsoft-edge-stable | brave-browser
Section: net
Priority: optional
Homepage: https://github.com/misal1337
Description: Wake wired PCs on your UniFi sites from anywhere
 Uniwake sends Wake-on-LAN requests through UniFi Site Manager and the
 Wake-on-LAN action of UniFi Network 11.1.58 or newer, so a PC at one site
 can wake a PC at another without port forwarding or a VPN. It needs a
 Site Manager API key.
`, version, arch, (size+1023)/1024)
	ctl, err := tarGz([]file{{"control", 0o644, []byte(control)}, {"md5sums", 0o644, []byte(sums.String())}})
	if err != nil {
		return err
	}
	var ar bytes.Buffer
	ar.WriteString("!<arch>\n")
	member := func(name string, b []byte) {
		fmt.Fprintf(&ar, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, stamp.Unix(), 0, 0, "100644", len(b))
		ar.Write(b)
		if len(b)%2 == 1 {
			ar.WriteByte('\n')
		}
	}
	member("debian-binary", []byte("2.0\n"))
	member("control.tar.gz", ctl)
	member("data.tar.gz", data)
	return os.WriteFile(out, ar.Bytes(), 0o644)
}

// fat joins Mach-O binaries into one universal binary.
func fat(bins ...[]byte) ([]byte, error) {
	const align = 14 // 16 KB, what Apple's tools use for arm64
	var out bytes.Buffer
	binary.Write(&out, binary.BigEndian, [2]uint32{0xCAFEBABE, uint32(len(bins))})
	off := uint32(1 << align)
	type entry struct{ cpu, sub, off, size, align uint32 }
	var ents []entry
	for _, b := range bins {
		if len(b) < 12 || binary.LittleEndian.Uint32(b) != 0xFEEDFACF {
			return nil, fmt.Errorf("not a 64-bit Mach-O binary")
		}
		cpu, sub := binary.LittleEndian.Uint32(b[4:]), binary.LittleEndian.Uint32(b[8:])
		ents = append(ents, entry{cpu, sub &^ 0xFF000000, off, uint32(len(b)), align})
		off += uint32(len(b))
		off = (off + 1<<align - 1) &^ (1<<align - 1)
	}
	for _, e := range ents {
		binary.Write(&out, binary.BigEndian, e)
	}
	for i, b := range bins {
		for uint32(out.Len()) < ents[i].off {
			out.WriteByte(0)
		}
		out.Write(b)
	}
	return out.Bytes(), nil
}

func makeMac(amd64, arm64, version, icns, out string) error {
	a, err := os.ReadFile(amd64)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(arm64)
	if err != nil {
		return err
	}
	exe, err := fat(a, b)
	if err != nil {
		return err
	}
	icon, err := os.ReadFile(icns)
	if err != nil {
		return err
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>Uniwake</string>
	<key>CFBundleDisplayName</key><string>Uniwake</string>
	<key>CFBundleIdentifier</key><string>com.github.misal1337.uniwake</string>
	<key>CFBundleExecutable</key><string>uniwake</string>
	<key>CFBundleIconFile</key><string>AppIcon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>%s</string>
	<key>CFBundleVersion</key><string>%s</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
	<key>LSUIElement</key><true/>
	<key>NSHumanReadableCopyright</key><string>Copyright © 2026 misal1337. MIT License.</string>
</dict>
</plist>
`, version, version)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, mode os.FileMode, data []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	for _, d := range []string{"Uniwake.app/", "Uniwake.app/Contents/", "Uniwake.app/Contents/MacOS/", "Uniwake.app/Contents/Resources/"} {
		h := &zip.FileHeader{Name: d, Modified: stamp}
		h.SetMode(os.ModeDir | 0o755)
		if _, err := zw.CreateHeader(h); err != nil {
			return err
		}
	}
	if err := add("Uniwake.app/Contents/Info.plist", 0o644, []byte(plist)); err != nil {
		return err
	}
	if err := add("Uniwake.app/Contents/PkgInfo", 0o644, []byte("APPL????")); err != nil {
		return err
	}
	if err := add("Uniwake.app/Contents/MacOS/uniwake", 0o755, exe); err != nil {
		return err
	}
	if err := add("Uniwake.app/Contents/Resources/AppIcon.icns", 0o644, icon); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}
