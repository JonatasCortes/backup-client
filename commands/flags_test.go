package commands

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"
)

const flagsTestSynopsis = "backup-client sample [options]"

const flagsTestSecret = "m_3f9a1c7e5b2d4a60:0123456789abcdef0123456789abcdef"

func flagsTestNewSet() *flag.FlagSet {
	fs := newFlagSet("sample")
	fs.String("name", "", "name of the folder")
	fs.String("label", "", "text that identifies the snapshot")
	return fs
}

func TestParseFlagsAcceptsKnownOptions(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantName string
	}{
		{"no options", nil, ""},
		{"value after the option", []string{"--name", "Fotos"}, "Fotos"},
		{"value joined by equals sign", []string{"--name=Fotos"}, "Fotos"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flagsTestNewSet()
			var stdout bytes.Buffer

			err := parseFlags(fs, tt.args, flagsTestSynopsis, &stdout)

			if err != nil {
				t.Fatalf("parseFlags() error = %v, want nil", err)
			}
			if got := fs.Lookup("name").Value.String(); got != tt.wantName {
				t.Errorf("--name = %q, want %q", got, tt.wantName)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestParseFlagsHelpPrintsSynopsisAndSortedOptions(t *testing.T) {
	for _, helpFlag := range []string{"--help", "-h"} {
		t.Run(helpFlag, func(t *testing.T) {
			fs := flagsTestNewSet()
			var stdout bytes.Buffer

			err := parseFlags(fs, []string{helpFlag}, flagsTestSynopsis, &stdout)

			if !errors.Is(err, flag.ErrHelp) {
				t.Fatalf("parseFlags() error = %v, want flag.ErrHelp", err)
			}
			help := stdout.String()
			synopsisAt := strings.Index(help, flagsTestSynopsis)
			labelAt := strings.Index(help, "--label")
			nameAt := strings.Index(help, "--name")
			if synopsisAt < 0 || labelAt < 0 || nameAt < 0 {
				t.Fatalf("help = %q, want the synopsis and both options", help)
			}
			if !(synopsisAt < labelAt && labelAt < nameAt) {
				t.Errorf("help = %q, want the synopsis, then --label, then --name", help)
			}
			for _, usage := range []string{"name of the folder", "text that identifies the snapshot"} {
				if !strings.Contains(help, usage) {
					t.Errorf("help = %q, want the description %q", help, usage)
				}
			}
		})
	}
}

func TestParseFlagsRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown option", []string{"--foo"}, "flag provided but not defined"},
		{"stray argument", []string{"folder"}, "unexpected argument"},
		{"stray argument after an option", []string{"--name", "Fotos", "folder"}, "unexpected argument"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer

			err := parseFlags(flagsTestNewSet(), tt.args, flagsTestSynopsis, &stdout)

			if err == nil {
				t.Fatal("parseFlags() error = nil, want an error")
			}
			for _, want := range []string{tt.want, "run backup-client sample --help"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to contain %q", err, want)
				}
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestParseFlagsErrorsNeverRepeatTheArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"stray argument", []string{flagsTestSecret}},
		{"stray argument after an option", []string{"--name", "Fotos", flagsTestSecret}},
		{"malformed option syntax", []string{"---name=" + flagsTestSecret}},
		{"unknown option with a value", []string{"--credencial=" + flagsTestSecret}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parseFlags(flagsTestNewSet(), tt.args, flagsTestSynopsis, &bytes.Buffer{})

			if err == nil {
				t.Fatal("parseFlags() error = nil, want an error")
			}
			if strings.Contains(err.Error(), flagsTestSecret) {
				t.Errorf("error = %q, leaks the argument", err)
			}
		})
	}
}

func TestRequireOptions(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		required []string
		wantErr  string
	}{
		{"all present", []string{"--name", "Fotos", "--label", "x"}, []string{"name", "label"}, ""},
		{"not provided", nil, []string{"name"}, "missing required option --name"},
		{"empty value", []string{"--name="}, []string{"name"}, "missing required option --name"},
		{"only spaces", []string{"--name", "   "}, []string{"name"}, "missing required option --name"},
		{"first missing one is reported", nil, []string{"name", "label"}, "missing required option --name"},
		{"later missing one is reported", []string{"--name", "Fotos"}, []string{"name", "label"}, "missing required option --label"},
		{"option not registered", nil, []string{"other"}, "option --other is not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flagsTestNewSet()
			if err := fs.Parse(tt.args); err != nil {
				t.Fatalf("parsing %v: %v", tt.args, err)
			}

			err := requireOptions(fs, tt.required...)

			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("requireOptions() error = %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("requireOptions() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
