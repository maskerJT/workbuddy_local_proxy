//go:build ignore

// Generate resource-only COFF objects without a Windows SDK or third-party
// compiler. The Go linker assigns the final addresses of the six data entries.
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// Draw on a 100-unit grid. The speech bubble surrounds two peaks and a glint.
func sample(x, y float64) color.NRGBA {
	inside := func(cx, cy, w, h, r float64) bool {
		dx := max(0, math.Abs(x-cx)-w/2+r)
		dy := max(0, math.Abs(y-cy)-h/2+r)
		return dx*dx+dy*dy <= r*r
	}
	if !inside(50, 50, 98, 98, 23) {
		return color.NRGBA{}
	}
	tail := y >= 64 && y <= 84 && x >= 29-(y-64)*0.15 && x < 26+(84-y)*1.55
	if !inside(50, 47, 70, 56, 14) && !tail {
		return color.NRGBA{8, 109, 99, 255}
	}
	teal := color.NRGBA{6, 128, 113, 255}
	if inside(50, 54, 51, 22, 5) {
		if y >= 43+math.Abs(x-40)*1.08 {
			return teal
		}
		if y >= 49+math.Abs(x-61)*0.93 {
			return color.NRGBA{43, 197, 163, 255}
		}
	}
	if math.Sqrt(math.Abs(x-61)/10)+math.Sqrt(math.Abs(y-35)/9) <= 1.16 {
		return teal
	}
	return color.NRGBA{255, 255, 255, 255}
}

func icon(n int) []byte {
	const aa = 8
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	step := 100.0 / float64(aa*n)
	for y := range n {
		for x := range n {
			var r, g, b, a int
			for i := range aa * aa {
				c := sample((float64(aa*x+i%aa)+.5)*step, (float64(aa*y+i/aa)+.5)*step)
				if c.A > 0 {
					r += int(c.R)
					g += int(c.G)
					b += int(c.B)
					a++
				}
			}
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{byte(r / a), byte(g / a), byte(b / a), byte(a * 255 / (aa * aa))})
			}
		}
	}
	var pngData bytes.Buffer
	check(png.Encode(&pngData, img))
	return pngData.Bytes()
}

var le = binary.LittleEndian

func resources() ([]byte, []uint32) {
	sizes := []int{16, 32, 48, 256}
	var group bytes.Buffer
	check(binary.Write(&group, le, []uint16{0, 1, uint16(len(sizes))}))
	var icons [][]byte
	for i, n := range sizes {
		img := icon(n)
		icons = append(icons, img)
		// GRPICONDIRENTRY: zero width/height denotes a 256px image.
		group.Write([]byte{byte(n), byte(n), 0, 0})
		check(binary.Write(&group, le, []uint16{1, 32}))
		check(binary.Write(&group, le, uint32(len(img))))
		check(binary.Write(&group, le, uint16(i+1)))
	}
	manifest, err := os.ReadFile("app.manifest")
	check(err)
	manifest = bytes.ReplaceAll(manifest, []byte("\r\n"), []byte("\n"))
	// Resource directory levels: type, numeric ID, neutral language.
	types := []struct {
		id    uint32
		items [][]byte
	}{
		{3, icons}, {14, [][]byte{group.Bytes()}}, {24, [][]byte{manifest}},
	}
	var data []byte
	var reloc []uint32
	dir := func(count int) int {
		offset := len(data)
		data = append(data, make([]byte, 16+8*count)...)
		le.PutUint16(data[offset+14:], uint16(count))
		return offset + 16
	}
	branch := func(entry int, id uint32, count int) int {
		le.PutUint32(data[entry:], id)
		le.PutUint32(data[entry+4:], uint32(len(data))|0x80000000)
		return dir(count)
	}
	root := dir(len(types))
	for i, t := range types {
		names := branch(root+8*i, t.id, len(t.items))
		for j, item := range t.items {
			lang := branch(names+8*j, uint32(j+1), 1)
			offset := len(data)
			le.PutUint32(data[lang+4:], uint32(offset))
			reloc = append(reloc, uint32(offset))
			data = append(data, make([]byte, 16)...)
			le.PutUint32(data[offset:], uint32(offset+16))
			le.PutUint32(data[offset+4:], uint32(len(item)))
			data = append(data, item...)
			for len(data)%4 != 0 {
				data = append(data, 0)
			}
		}
	}
	return data, reloc
}

func main() {
	data, reloc := resources()
	for _, arch := range []struct {
		name              string
		machine, addr32nb uint16
	}{
		{"amd64", pe.IMAGE_FILE_MACHINE_AMD64, 3},
		{"arm64", pe.IMAGE_FILE_MACHINE_ARM64, 2},
	} {
		var out bytes.Buffer
		write := func(v any) { check(binary.Write(&out, le, v)) }
		var section pe.SectionHeader32
		copy(section.Name[:], ".rsrc")
		section.PointerToRawData = uint32(binary.Size(pe.FileHeader{}) + binary.Size(section))
		section.SizeOfRawData = uint32(len(data))
		section.PointerToRelocations = section.PointerToRawData + section.SizeOfRawData
		section.NumberOfRelocations = uint16(len(reloc))
		section.Characteristics = pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ
		write(pe.FileHeader{Machine: arch.machine, NumberOfSections: 1, NumberOfSymbols: 1,
			PointerToSymbolTable: section.PointerToRelocations + uint32(len(reloc)*binary.Size(pe.Reloc{}))})
		write(section)
		out.Write(data)
		for _, offset := range reloc {
			write(pe.Reloc{VirtualAddress: offset, Type: arch.addr32nb})
		}
		write(pe.COFFSymbol{Name: section.Name, SectionNumber: 1, StorageClass: 3})
		write(uint32(4)) // Empty COFF string table.
		check(os.WriteFile("icon_windows_"+arch.name+".syso", out.Bytes(), 0644))
	}
}
