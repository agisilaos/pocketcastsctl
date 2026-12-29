package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

func (cli commandHost) errln(a ...any) {
	fmt.Fprintln(cli.stderr, a...)
}

func (cli commandHost) errf(format string, a ...any) {
	fmt.Fprintf(cli.stderr, format, a...)
}

func (cli commandHost) printJSON(v any) error {
	enc := json.NewEncoder(cli.checkedStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// Keep the first failure across a multi-line report. A later write must
// never fill the gap left by a partial row.
type checkedWriter struct {
	dst io.Writer
	err error
}

func (cli commandHost) checkedStdout() *checkedWriter {
	return &checkedWriter{dst: cli.stdout}
}

func (cli commandHost) checkedStderr() *checkedWriter {
	return &checkedWriter{dst: cli.stderr}
}

func (w *checkedWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.dst.Write(p)
	return w.record(n, len(p), err)
}

func (w *checkedWriter) WriteString(s string) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := io.WriteString(w.dst, s)
	return w.record(n, len(s), err)
}

func (w *checkedWriter) record(n, size int, err error) (int, error) {
	if err == nil && n != size {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func (cli commandHost) writeLine(line string) error {
	_, err := cli.checkedStdout().WriteString(line + "\n")
	return err
}

func reportFormat(jsonOut, plain bool) string {
	if jsonOut {
		return "JSON"
	}
	if plain {
		return "plain output"
	}
	return "output"
}

func (cli commandHost) outputStatus(command string, err error) int {
	if err == nil {
		return 0
	}
	cli.errf("%s: failed to write output: %v\n", command, err)
	return 1
}

func (cli commandHost) plainStatus(command string, err error) int {
	if err != nil {
		cli.errf("%s: failed to write plain output: %v\n", command, err)
		return 1
	}
	return 0
}

func (cli commandHost) renderJSON(command string, v any) int {
	if err := cli.printJSON(v); err != nil {
		cli.errf("%s: failed to write JSON: %v\n", command, err)
		return 1
	}
	return 0
}

func (cli commandHost) printRawOrPrettyJSON(body []byte, raw bool) error {
	if !raw && len(body) == 0 {
		return cli.writeLine("ok")
	}
	var out bytes.Buffer
	if raw || json.Indent(&out, bytes.TrimRight(body, " \t\r\n"), "", "  ") != nil {
		out.Reset()
		out.Grow(len(body) + 1)
		out.Write(body)
	}
	out.WriteByte('\n')
	_, err := cli.checkedStdout().Write(out.Bytes())
	return err
}
