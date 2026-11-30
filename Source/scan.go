package main

// `uniwake key scan <paths…>`: a release guard. It looks through files for the API key saved on
// this computer (decrypted in memory only, never printed) and for anything else shaped like a
// Site Manager key, so a key can't slip into the source or a build. build.ps1 runs it on every
// build and the git pre-commit hook on every commit. Exit code 1 = the saved key was found.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
)

// Site Manager keys are 32 letters and digits; requiring upper case, lower case and a digit skips
// hex hashes and ordinary words.
var keyShape = regexp.MustCompile(`\b[A-Za-z0-9]{32}\b`)

func mixed(s string) bool {
	var up, low, dig bool
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z':
			up = true
		case c >= 'a' && c <= 'z':
			low = true
		case c >= '0' && c <= '9':
			dig = true
		}
	}
	return up && low && dig
}

var textExt = map[string]bool{".go": true, ".js": true, ".html": true, ".css": true, ".md": true, ".ps1": true, ".json": true, ".txt": true, ".mod": true, ".sum": true, ".yml": true, ".yaml": true, ".sh": true, "": true}

func cliKeyScan(paths []string) int {
	key, err := readKey()
	if err != nil {
		key = ""
		fmt.Println("No API key is saved on this computer: checking for key-shaped text only.")
	}
	var needles [][]byte
	if key != "" {
		needles = append(needles, []byte(key))
		u := utf16.Encode([]rune(key)) // as Windows programs store text
		b := make([]byte, 0, len(u)*2)
		for _, r := range u {
			b = append(b, byte(r), byte(r>>8))
		}
		needles = append(needles, b)
	}
	found, warned, files := 0, 0, 0
	for _, root := range paths {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() > 300<<20 {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			files++
			for _, n := range needles {
				if bytes.Contains(data, n) {
					fmt.Println("FOUND THE SAVED API KEY IN:", p)
					found++
					break
				}
			}
			if textExt[strings.ToLower(filepath.Ext(p))] && !bytes.Contains(data[:min(len(data), 8000)], []byte{0}) {
				for _, m := range keyShape.FindAllString(string(data), -1) {
					if mixed(m) && m != key {
						fmt.Printf("Looks like an API key (check it): %s: %s…\n", p, m[:6])
						warned++
					}
				}
			}
			return nil
		})
	}
	switch {
	case found > 0:
		fmt.Printf("Scanned %d files: the saved API key is in %d of them. Remove it before publishing.\n", files, found)
		return 1
	case warned > 0:
		fmt.Printf("Scanned %d files: the saved key isn't in them, but %d key-shaped strings are (listed above).\n", files, warned)
		return 0
	}
	fmt.Printf("Scanned %d files: no API key found.\n", files)
	return 0
}
