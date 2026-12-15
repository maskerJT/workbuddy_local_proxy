//go:build ignore

// Generate resource-only COFF objects without a Windows SDK or third-party
// compiler. The Go linker assigns the final addresses of the data entries.
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// Average the covered area of each source pixel in premultiplied RGBA.
// Integer weights keep the transparent edges clean at small sizes and the
// generated resource objects reproducible across build hosts.
func icon(src image.Image, n int) []byte {
	side := src.Bounds().Dx()
	full := uint64(side*side) * 0xffff
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			left, top := x*side, y*side
			right, bottom := left+side, top+side
			var r, g, b, a uint64
			for sy := top / n; sy*n < bottom; sy++ {
				h := min(bottom, (sy+1)*n) - max(top, sy*n)
				for sx := left / n; sx*n < right; sx++ {
					w := min(right, (sx+1)*n) - max(left, sx*n)
					weight := uint64(w * h)
					pr, pg, pb, pa := src.At(sx, sy).RGBA()
					r += uint64(pr) * weight
					g += uint64(pg) * weight
					b += uint64(pb) * weight
					a += uint64(pa) * weight
				}
			}
			if a != 0 {
				channel := func(sum uint64) byte { return byte((sum*255 + a/2) / a) }
				img.SetNRGBA(x, y, color.NRGBA{channel(r), channel(g), channel(b), byte((a*255 + full/2) / full)})
			}
		}
	}
	var pngData bytes.Buffer
	check(png.Encode(&pngData, img))
	return pngData.Bytes()
}

var le = binary.LittleEndian

func resources() ([]byte, []uint32) {
	master, err := os.ReadFile("../../packaging/macos/ProxyKey.png")
	check(err)
	src, err := png.Decode(bytes.NewReader(master))
	check(err)
	if src.Bounds().Dx() != src.Bounds().Dy() || src.Bounds().Dx() < 256 {
		panic("expected a square icon master at least 256px wide")
	}
	sizes := []int{16, 20, 24, 28, 32, 40, 44, 48, 56, 64, 88, 96, 128, 256}
	var group bytes.Buffer
	check(binary.Write(&group, le, []uint16{0, 1, uint16(len(sizes))}))
	var icons [][]byte
	for i, n := range sizes {
		img := icon(src, n)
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
