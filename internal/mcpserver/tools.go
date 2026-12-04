package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	MaxInputBytes  = 64 << 10
	maxOutputBytes = 256 << 10
	maxJSONDepth   = 32
)

type TextInput struct {
	Text string `json:"text" jsonschema:"Caller-supplied UTF-8 text (at most 64 KiB)"`
}

type TextMetrics struct {
	Bytes      int `json:"bytes"`
	Characters int `json:"characters"`
	Words      int `json:"words"`
	Lines      int `json:"lines"`
}

type JSONInput struct {
	JSON string `json:"json" jsonschema:"One caller-supplied JSON value as text (at most 64 KiB)"`
}

type FormattedJSON struct {
	JSON string `json:"json"`
}

func New() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "gemmadesktop", Version: "1.0.0"}, nil)
	annotations := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	mcp.AddTool(server, &mcp.Tool{
		Name: "text_metrics", Description: "Count UTF-8 bytes, Unicode characters, whitespace-delimited words, and lines in the supplied text. Uses no files or network.", Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TextInput) (*mcp.CallToolResult, TextMetrics, error) {
		metrics, err := MeasureText(ctx, in.Text)
		return nil, metrics, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "format_json", Description: "Validate and indent the supplied JSON without changing keys or values. Uses no files or network.", Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in JSONInput) (*mcp.CallToolResult, FormattedJSON, error) {
		formatted, err := FormatJSON(ctx, in.JSON)
		return nil, FormattedJSON{JSON: formatted}, err
	})
	return server
}

func RunStdio(ctx context.Context) error {
	// A 64 KiB value can occupy six times that much on the wire as JSON escapes.
	return New().Run(ctx, &mcp.StdioTransport{MaxLineLength: 512 << 10})
}

func MeasureText(ctx context.Context, text string) (TextMetrics, error) {
	if err := validateInput(ctx, text); err != nil {
		return TextMetrics{}, err
	}
	metrics := TextMetrics{Bytes: len(text)}
	var inWord bool
	for _, r := range text {
		metrics.Characters++
		if r == '\n' {
			metrics.Lines++
		}
		space := unicode.IsSpace(r)
		if !space && !inWord {
			metrics.Words++
		}
		inWord = !space
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		metrics.Lines++
	}
	return metrics, ctx.Err()
}

func FormatJSON(ctx context.Context, text string) (string, error) {
	if err := validateInput(ctx, text); err != nil {
		return "", err
	}
	input := []byte(strings.Trim(text, " \t\r\n"))
	if !json.Valid(input) {
		return "", errors.New("Supply exactly one valid JSON value")
	}
	// Cap nesting before indentation. Input and depth bounds also limit the
	// buffer size even when indentation would exceed our own output limit.
	depth, quoted, escaped := 0, false, false
	for _, b := range input {
		if quoted {
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				quoted = false
			}
			continue
		}
		switch b {
		case '"':
			quoted = true
		case '{', '[':
			depth++
			if depth > maxJSONDepth {
				return "", errors.New("JSON exceeds 32 levels of nesting")
			}
		case '}', ']':
			depth--
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err := json.Indent(&output, input, "", "  "); err != nil {
		return "", err
	}
	if output.Len() > maxOutputBytes {
		return "", errors.New("Formatted JSON exceeds 256 KiB")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return output.String(), nil
}

func validateInput(ctx context.Context, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(text) > MaxInputBytes {
		return errors.New("Input exceeds 64 KiB")
	}
	if !utf8.ValidString(text) {
		return errors.New("Input must be valid UTF-8")
	}
	return nil
}
