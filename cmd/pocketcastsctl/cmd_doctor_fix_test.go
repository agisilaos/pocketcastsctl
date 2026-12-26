package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"pocketcastsctl/internal/config"
	"testing"
)

func TestRunDoctorApplyRequiresFix(t *testing.T) {
	code, _, stderr := runForTest(t, []string{"doctor", "--apply"}, "")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "--apply requires --fix") {
		t.Fatalf("stderr missing apply/fix requirement: %q", stderr)
	}
}

func TestRunDoctorQuickFixJSONIncludesSuggestedFixes(t *testing.T) {
	code, stdout, stderr := runForTest(t, []string{"doctor", "--quick", "--fix", "--json"}, "")
	if code != 0 && code != 1 {
		t.Fatalf("exit code = %d, want 0 or 1; stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "\"suggested_fixes\"") {
		t.Fatalf("stdout missing suggested_fixes: %q", stdout)
	}
}

func TestDoctorRepairPlanAndApplication(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(config.EnvConfigPath, path)
	checks := []doctorCheck{
		{ID: "unrelated_id", Code: "doctor.config.missing", Status: "warn"},
		{Code: "doctor.config.missing", Status: "warn"},
		{ID: "config_file", Code: "doctor.auth.invalid", Status: "fail"},
	}
	want := []doctorFixAction{{Action: doctorRepairConfigInit, Command: cli.cliCommand("config init")}}
	if got := planDoctorFixes(checks, cli.doctorCodeCatalog("")); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %+v, want %+v", got, want)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("planning mutated config: %v", err)
	}
	results := applyDoctorFixes(checks, cli.doctorCodeCatalog(""))
	if len(results) != 1 || results[0].Action != "config_init" || results[0].Command != want[0].Command || results[0].Status != "ok" {
		t.Fatalf("apply = %+v", results)
	}
	cfg, err := config.Load()
	if err != nil || !reflect.DeepEqual(cfg, config.Default()) {
		t.Fatalf("resulting config = %+v, %v", cfg, err)
	}
	original := []byte(`{"browser":"dia","unknown":"preserve","api_headers":{}}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	results = applyDoctorFixes(checks, cli.doctorCodeCatalog(""))
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) || len(results) != 1 || results[0].Message != "config already exists; skipped" {
		t.Fatalf("existing config not preserved: %q %v %+v", got, err, results)
	}
}

func TestDoctorRepairsOnlySupportedFailures(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	var checks []doctorCheck
	for code, entry := range cli.doctorCodeCatalog("") {
		if entry.Repair != "" && (entry.Repair != doctorRepairConfigInit || len(entry.Commands) != 1) {
			t.Fatalf("unsupported repair descriptor %s: %+v", code, entry)
		}
		if code != "doctor.config.missing" {
			checks = append(checks, doctorCheck{ID: "config_file", Code: code, Status: "fail"})
		}
	}
	checks = append(checks, doctorCheck{Code: "doctor.config.missing", Status: "ok"})
	if got := planDoctorFixes(checks, cli.doctorCodeCatalog("")); len(got) != 0 {
		t.Fatalf("unsupported/healthy checks planned repairs: %+v", got)
	}
}

func TestDoctorApplyReportsWriteFailure(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	parent := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(parent, []byte("scratch"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, filepath.Join(parent, "config.json"))
	results := applyDoctorFixes([]doctorCheck{{Code: "doctor.config.missing", Status: "warn"}}, cli.doctorCodeCatalog(""))
	if len(results) != 1 || !hasFailedDoctorFix(results) {
		t.Fatalf("failed repair not reported: %+v", results)
	}
}

func TestDoctorApplyFailureAffectsExitStatus(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	toolsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(toolsDir, "osascript"), []byte("scratch"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", toolsDir)
	parent := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(parent, []byte("scratch"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, filepath.Join(parent, "config.json"))
	t.Setenv(config.EnvAccessToken, "")
	previous := cli.applicationAvailable
	cli.applicationAvailable = func(string) bool { return true }
	t.Cleanup(func() { cli.applicationAvailable = previous })
	exit, stdout, stderr := cli.runForTestWithRunner(t, []string{"--quick", "--fix", "--apply", "--json"}, "", func(cli invocation, args []string) int {
		return cli.runDoctor(args, config.Default())
	})
	var report struct {
		Counts  map[string]int    `json:"counts"`
		Repairs []doctorFixResult `json:"applied_fixes"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if exit != 1 || stderr != "" || report.Counts["fail"] != 0 || len(report.Repairs) != 1 || report.Repairs[0].Status != "fail" {
		t.Fatalf("repair failure must affect exit despite no failing checks: exit=%d stderr=%q report=%+v", exit, stderr, report)
	}
}
