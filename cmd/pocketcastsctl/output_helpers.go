package main

import (
	"encoding/json"
	"fmt"
)

func (cli commandHost) outln(a ...any) {
	fmt.Fprintln(cli.stdout, a...)
}

func (cli commandHost) outprintf(format string, a ...any) {
	fmt.Fprintf(cli.stdout, format, a...)
}

func (cli commandHost) errln(a ...any) {
	fmt.Fprintln(cli.stderr, a...)
}

func (cli commandHost) errf(format string, a ...any) {
	fmt.Fprintf(cli.stderr, format, a...)
}

func (cli commandHost) printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	cli.outln(string(b))
	return nil
}

func (cli commandHost) printRawOrPrettyJSON(body []byte, raw bool) {
	if raw {
		cli.outln(string(body))
		return
	}
	if len(body) == 0 {
		cli.outln("ok")
		return
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		cli.outln(string(body))
		return
	}
	_ = cli.printJSON(v)
}
