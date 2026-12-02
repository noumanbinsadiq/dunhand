// Command fatmacho joins thin Mach-O executables into one universal ("fat") binary, like `lipo -create`,
// so the release can be built on any OS. Usage: fatmacho -o out in1 in2 ...
package main

import (
	"debug/macho"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
)

const align = 14 // 2^14 = 16 KiB, what lipo uses for arm64

func main() {
	out := flag.String("o", "", "output file")
	flag.Parse()
	if *out == "" || flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "usage: fatmacho -o out thin1 thin2 ...")
		os.Exit(2)
	}
	type slice struct {
		cpu, sub uint32
		data     []byte
	}
	var slices []slice
	for _, p := range flag.Args() {
		f, err := macho.Open(p)
		check(err)
		data, err := os.ReadFile(p)
		check(err)
		slices = append(slices, slice{uint32(f.Cpu), f.SubCpu, data})
		f.Close()
	}
	n := len(slices)
	off := uint32(8 + 20*n)
	var hdr []byte
	hdr = binary.BigEndian.AppendUint32(hdr, macho.MagicFat)
	hdr = binary.BigEndian.AppendUint32(hdr, uint32(n))
	offs := make([]uint32, n)
	for i, s := range slices {
		off = (off + (1<<align - 1)) &^ (1<<align - 1)
		offs[i] = off
		for _, v := range []uint32{s.cpu, s.sub, off, uint32(len(s.data)), align} {
			hdr = binary.BigEndian.AppendUint32(hdr, v)
		}
		off += uint32(len(s.data))
	}
	buf := make([]byte, off)
	copy(buf, hdr)
	for i, s := range slices {
		copy(buf[offs[i]:], s.data)
	}
	check(os.WriteFile(*out, buf, 0o755))
	ff, err := macho.OpenFat(*out) // verify it parses back
	check(err)
	for _, a := range ff.Arches {
		fmt.Printf("%s: %v\n", *out, a.Cpu)
	}
	ff.Close()
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatmacho:", err)
		os.Exit(1)
	}
}
