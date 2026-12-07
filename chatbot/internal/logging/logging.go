package logging

import (
	"io"
	"log/slog"
	"strings"
	"time"
)

// New crea un logger JSON de una línea por evento con service="chatbot".
func New(out io.Writer) *slog.Logger {
	handler := slog.NewJSONHandler(out, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey:
				return slog.String("ts", a.Value.Time().UTC().Format(time.RFC3339Nano))
			case slog.LevelKey:
				return slog.String("level", strings.ToLower(a.Value.String()))
			case slog.MessageKey:
				return slog.String("msg", a.Value.String())
			default:
				return a
			}
		},
	})
	return slog.New(handler).With("service", "chatbot")
}
