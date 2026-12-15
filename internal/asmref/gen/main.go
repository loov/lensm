// Command gen flattens CPU ISA XML into internal/asmref/table.json.gz.
//
// `go generate ./internal/asmref` runs it on the downloaded ARM AArch64 ISA
// XML release and uops.info instructions.xml under data/. Without flags it
// reads the small checked-in fixtures instead. See ../README.md for source
// versions and URLs.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
)

func main() {
	armDir := flag.String("arm", "gen/testdata/arm", "directory of ARM AArch64 ISA XML files")
	x86File := flag.String("x86", "gen/testdata/x86/instructions.xml", "uops.info instructions.xml path")
	out := flag.String("out", "table.json.gz", "output path (gzip-compressed JSON)")
	simd := flag.String("simd", "", "output Go file for SIMD operand roles")
	flag.Parse()

	b := NewBuilder()
	if *armDir != "" {
		if err := ParseARMDir(b, *armDir); err != nil {
			log.Fatalf("arm: %v", err)
		}
	}
	if *x86File != "" {
		if err := ParseX86File(b, *x86File); err != nil {
			log.Fatalf("x86: %v", err)
		}
	}

	if *simd != "" {
		if err := b.writeSIMD(*simd); err != nil {
			log.Fatal(err)
		}
	}
	table := b.Table()

	if missing := missingCoverage(table); len(missing) > 0 {
		sample := missing
		if len(sample) > 20 {
			sample = sample[:20]
		}
		fmt.Fprintf(os.Stderr, "asmref: %d mnemonic(s) known to x/arch are not in the table (e.g. %s)\n",
			len(missing), strings.Join(sample, ", "))
	}

	data, err := json.Marshal(table)
	if err != nil {
		log.Fatalf("marshal: %v", err)
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(data); err != nil {
		log.Fatalf("gzip: %v", err)
	}
	if err := zw.Close(); err != nil {
		log.Fatalf("gzip: %v", err)
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		log.Fatalf("write %s: %v", *out, err)
	}
	fmt.Fprintf(os.Stderr, "asmref: wrote %d mnemonics to %s (%d KB gzipped)\n", len(table), *out, buf.Len()/1024)
}
