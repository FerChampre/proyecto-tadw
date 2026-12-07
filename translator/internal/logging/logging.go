package logging

import (
	"io"
	"log/slog"
	"strings"
	"time"
)

const ServiceName = "translator"

// New crea un logger JSON por línea hacia output.
func New(output io.Writer) *slog.Logger {
	return NewWithLevel(output, slog.LevelInfo)
}

// NewWithLevel crea un logger JSON con nivel mínimo configurable.
func NewWithLevel(output io.Writer, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(output, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return attr
			}
			switch attr.Key {
			case slog.TimeKey:
				if attr.Value.Kind() == slog.KindTime {
					return slog.String("ts", attr.Value.Time().UTC().Format(time.RFC3339))
				}
				return slog.String("ts", attr.Value.String())
			case slog.LevelKey:
				if lvl, ok := attr.Value.Any().(slog.Level); ok {
					return slog.String("level", strings.ToLower(lvl.String()))
				}
				return slog.String("level", strings.ToLower(attr.Value.String()))
			default:
				return attr
			}
		},
	})
	return slog.New(handler).With("service", ServiceName)
}
