package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"reflect"
	"testing"
)

func TestDispatch(t *testing.T) {
	var usageBuf bytes.Buffer
	printUsage(&usageBuf)
	usageText := usageBuf.String()

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	var capturedArgs []string

	testHandlers := map[string]handler{
		"backup":    recordingHandler(nil, &capturedArgs),
		"boom":      recordingHandler(errors.New("boom"), &capturedArgs),
		"helpcmd":   recordingHandler(flag.ErrHelp, &capturedArgs),
		"cancelcmd": recordingHandler(errors.New("boom"), &capturedArgs),
		"wrapcmd":   recordingHandler(fmt.Errorf("x: %w", flag.ErrHelp), &capturedArgs),
	}

	tests := []struct {
		name       string
		args       []string
		ctx        context.Context
		wantCode   int
		wantStdout string
		wantStderr string
		wantArgs   []string
	}{
		{"Sem parâmetros", []string{}, context.Background(), 1, "", usageText, nil},
		{"Opção --help", []string{"--help"}, context.Background(), 0, usageText, "", nil},
		{"Opção -h", []string{"-h"}, context.Background(), 0, usageText, "", nil},
		{"Opção help", []string{"help"}, context.Background(), 0, usageText, "", nil},
		{"Comando desconhecido", []string{"frobnicate"}, context.Background(), 1, "", "unknown command \"frobnicate\"\n" + usageText, nil},
		{"Comando conhecido com parâmetros", []string{"backup", "--path", "/tmp/x", "--label", "y"}, context.Background(), 0, "", "", []string{"--path", "/tmp/x", "--label", "y"}},
		{"Comando devolve um erro", []string{"boom"}, context.Background(), 1, "", "error: boom\n", nil},
		{"Comando devolve flag.ErrHelp", []string{"helpcmd"}, context.Background(), 0, "", "", nil},
		{"Comando com contexto cancelado", []string{"cancelcmd"}, canceledCtx, 1, "", "interrupted\n", nil},
		{"Comando com erro embrulhado (errors.Is)", []string{"wrapcmd"}, context.Background(), 0, "", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			capturedArgs = nil
			code, stdout, stderr := runCaptured(tt.ctx, tt.args, testHandlers)

			if code != tt.wantCode {
				t.Errorf("code = %d, want %d", code, tt.wantCode)
			}
			if stdout != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout, tt.wantStdout)
			}
			if stderr != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr, tt.wantStderr)
			}
			if tt.wantArgs != nil && !reflect.DeepEqual(capturedArgs, tt.wantArgs) {
				t.Errorf("args = %v, want %v", capturedArgs, tt.wantArgs)
			}
		})
	}
}

// recordingHandler creates a fake handler that saves the received arguments
// and returns the given error.
func recordingHandler(errToReturn error, capturedArgs *[]string) handler {
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
		*capturedArgs = args
		return errToReturn
	}
}

// runCaptured calls dispatch with two bytes.Buffer replacing standard outputs
// and returns the exit code alongside the generated texts.
func runCaptured(ctx context.Context, args []string, handlers map[string]handler) (int, string, string) {
	var outBuf, errBuf bytes.Buffer
	code := dispatch(ctx, args, &outBuf, &errBuf, handlers)
	return code, outBuf.String(), errBuf.String()
}
