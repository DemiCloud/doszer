package main

import (
	"fmt"
	"strconv"

	"github.com/DemiCloud/doszer/internal/imports"
	"github.com/DemiCloud/doszer/internal/output"
)

func runImports(args []string) error {
	fs := newFlags("imports")
	const help = `doszer imports - list the Windows functions an archive's programs import

Usage: doszer imports [options] FILE

Options:
` + flagFormatData + flagHelp
	if ok, err := parse(fs, args, help, 1, 1); !ok {
		return err
	}
	rep, _, err := imports.ScanCached(fs.Arg(0))
	if err != nil {
		return fmt.Errorf("imports: %w", err)
	}
	switch format {
	case output.CSV:
		var rows [][]string
		for _, d := range rep.DLLs {
			for _, f := range d.Funcs {
				ord := ""
				if f.Name == "" {
					ord = strconv.Itoa(f.Ordinal)
				}
				rows = append(rows, []string{d.Name, f.Name, ord, strconv.FormatBool(f.Delay), strconv.Itoa(f.Used)})
			}
		}
		return output.EncodeCSV(stdout, []string{"dll", "function", "ordinal", "delay", "used_by"}, rows)
	case output.Fancy, output.Plain:
		for i, d := range rep.DLLs {
			if i > 0 {
				fmt.Fprintln(stdout)
			}
			note := ""
			if d.Bundled {
				note = " (in the archive)"
			}
			fmt.Fprintf(stdout, "%s%s\n", d.Name, note)
			for _, f := range d.Funcs {
				name := f.Name
				if name == "" {
					name = "#" + strconv.Itoa(f.Ordinal)
				}
				fmt.Fprintf(stdout, "  %s\n", name)
			}
		}
		for _, s := range rep.Skip {
			fmt.Fprintf(stdout, "Skipped: %s\n", s)
		}
		return nil
	}
	return output.Encode(stdout, format, rep)
}
