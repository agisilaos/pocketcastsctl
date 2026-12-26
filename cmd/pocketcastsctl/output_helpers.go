package main

import (
	"encoding/json"
	"fmt"
	"io"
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
	return cli.writeLine(string(b))
}

func (cli commandHost) writeLine(line string) error {
	n, err := fmt.Fprintln(cli.stdout, line)
	if err == nil && n != len(line)+1 {
		return io.ErrShortWrite
	}
	return err
}

func (cli commandHost) renderJSON(command string, v any) int {
	if err := cli.printJSON(v); err != nil {
		cli.errf("%s: failed to write JSON: %v\n", command, err)
		return 1
	}
	return 0
}

func (cli commandHost) printRawOrPrettyJSON(body []byte, raw bool) error {
	if raw {
		return cli.writeLine(string(body))
	}
	if len(body) == 0 {
		return cli.writeLine("ok")
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return cli.writeLine(string(body))
	}
	return cli.printJSON(v)
}
