package appicon

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"testing"
)

func TestResourceObjects(t *testing.T) {
	sizes := []int{16, 20, 24, 28, 32, 40, 44, 48, 56, 64, 88, 96, 128, 256}
	manifest, err := os.ReadFile("app.manifest")
	if err != nil {
		t.Fatal(err)
	}
	manifest = bytes.ReplaceAll(manifest, []byte("\r\n"), []byte("\n"))
	for arch, machine := range map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64} {
		t.Run(arch, func(t *testing.T) {
			obj, err := pe.Open("icon_windows_" + arch + ".syso")
			if err != nil {
				t.Fatal(err)
			}
			defer obj.Close()
			section := obj.Section(".rsrc")
			if obj.Machine != machine || len(obj.Sections) != 1 || section == nil || len(section.Relocs) != len(sizes)+2 ||
				section.Characteristics != pe.IMAGE_SCN_CNT_INITIALIZED_DATA|pe.IMAGE_SCN_MEM_READ {
				t.Fatal("expected only a read-only resource section")
			}
			raw, err := section.Data()
			if err != nil {
				t.Fatal(err)
			}
			// Each relocation points to a resource data entry in the COFF object.
			entry := func(i int) []byte {
				data := raw[section.Relocs[i].VirtualAddress:]
				offset := binary.LittleEndian.Uint32(data)
				size := binary.LittleEndian.Uint32(data[4:])
				return raw[offset : offset+size]
			}
			group := entry(len(sizes))
			le := binary.LittleEndian
			if len(group) != 6+14*len(sizes) || le.Uint16(group) != 0 || le.Uint16(group[2:]) != 1 || int(le.Uint16(group[4:])) != len(sizes) {
				t.Fatal("invalid icon group")
			}
			for i, n := range sizes {
				data := entry(i)
				item := group[6+14*i:]
				if item[0] != byte(n) || item[1] != byte(n) || le.Uint16(item[4:]) != 1 || le.Uint16(item[6:]) != 32 ||
					int(le.Uint32(item[8:])) != len(data) || int(le.Uint16(item[12:])) != i+1 {
					t.Fatalf("bad group entry for %dpx icon", n)
				}
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil || img.Bounds().Dx() != n || img.Bounds().Dy() != n {
					t.Fatalf("invalid %dpx icon", n)
				}
				// All scales must retain a transparent corner and the gold key.
				_, _, _, alpha := img.At(0, 0).RGBA()
				gold := 0
				for y := range n / 2 {
					for x := range n / 2 {
						r, g, b, a := img.At(x, y).RGBA()
						if a > 0xe000 && r > 0xc000 && g > 0x8000 && b < 0x8000 {
							gold++
						}
					}
				}
				if alpha != 0 || gold == 0 {
					t.Fatalf("missing transparency or gold key at %dpx", n)
				}
			}
			if !bytes.Equal(entry(len(sizes)+1), manifest) {
				t.Fatal("stale manifest: run go generate ./internal/appicon")
			}
		})
	}
}
