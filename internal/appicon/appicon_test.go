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
			if obj.Machine != machine || len(obj.Sections) != 1 || section == nil || len(section.Relocs) != 6 ||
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
			for i, n := range []int{16, 32, 48, 256} {
				dim, err := png.DecodeConfig(bytes.NewReader(entry(i)))
				if err != nil || dim.Width != n || dim.Height != n {
					t.Fatalf("invalid %dpx icon", n)
				}
			}
			if !bytes.Equal(entry(5), manifest) {
				t.Fatal("stale manifest: run go generate ./internal/appicon")
			}
		})
	}
}
