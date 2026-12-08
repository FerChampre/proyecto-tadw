package inference

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"dcic-flix26/llm-adapter/internal/provider"
)

func output(rating, justification string) provider.Output {
	out := provider.Output{}
	if rating != "" {
		out.Rating = json.RawMessage(rating)
	}
	if justification != "" {
		out.Justification = json.RawMessage(justification)
	}
	return out
}

func TestNotaValida(t *testing.T) {
	for _, raw := range []string{"1", "3", "5", " 4 "} {
		result, _ := validate("r", output(raw, `"Bien"`))
		if result.Error != nil || *result.Rating != int(strings.TrimSpace(raw)[0]-'0') {
			t.Fatalf("%q: got %+v", raw, result)
		}
	}
}

func TestI2_I3_NotaInvalida(t *testing.T) {
	// I2: fuera de rango; I3: en texto; y los demás tipos que no son un entero JSON.
	for _, raw := range []string{"7", "0", "-1", `"4"`, "4.0", "4.5", "4e0", "true", "null", "[4]", "{}", "45"} {
		result, _ := validate("r", output(raw, `"Bien"`))
		if result.Error == nil || *result.Error != ErrorInvalidOutput || result.Rating != nil || result.Justification != nil {
			t.Fatalf("%s: got %+v, want invalid_output", raw, result)
		}
	}
}

func TestI4_SinSalidaEsInvalido(t *testing.T) {
	result, _ := validate("r", provider.Output{})
	if result.Error == nil {
		t.Fatalf("got %+v", result)
	}
}

func TestI6_JustificacionVaciaONoTexto(t *testing.T) {
	for _, raw := range []string{`""`, `"   \n "`, "null", "3", `["a"]`, ""} {
		result, _ := validate("r", output("3", raw))
		if result.Error == nil {
			t.Fatalf("%q: got %+v, want invalid_output", raw, result)
		}
	}
}

func TestJustificacionSeRecortaDeEspacios(t *testing.T) {
	result, truncated := validate("r", output("3", `"  Elogia el guion.  "`))
	if result.Error != nil || *result.Justification != "Elogia el guion." || truncated {
		t.Fatalf("got %+v", result)
	}
}

func TestI7_JustificacionLargaSeRecortaEnElUltimoEspacio(t *testing.T) {
	long := strings.Repeat("palabra ", 50) // 400 caracteres
	raw, _ := json.Marshal(long)
	result, truncated := validate("r", output("4", string(raw)))
	if result.Error != nil || !truncated {
		t.Fatalf("got %+v", result)
	}
	got := *result.Justification
	if n := utf8.RuneCountInString(got); n > MaxJustificationRunes || n < MaxJustificationRunes-8 {
		t.Fatalf("largo %d", n)
	}
	if !strings.HasSuffix(got, "palabra") {
		t.Fatalf("no cortó en un espacio: %q", got[len(got)-10:])
	}
}

func TestA4_SinEspaciosSeRecortaJustoEnElLimite(t *testing.T) {
	long := strings.Repeat("ñ", 400) // runas de dos bytes
	raw, _ := json.Marshal(long)
	result, truncated := validate("r", output("2", string(raw)))
	if !truncated || *result.Justification != strings.Repeat("ñ", MaxJustificationRunes) {
		t.Fatalf("got %d runas", utf8.RuneCountInString(*result.Justification))
	}
}

func TestJustificacionDeExactamente300NoSeRecorta(t *testing.T) {
	text := strings.Repeat("a", MaxJustificationRunes)
	raw, _ := json.Marshal(text)
	result, truncated := validate("r", output("2", string(raw)))
	if truncated || *result.Justification != text {
		t.Fatal("no debería recortar")
	}
}

func justification(t *testing.T, text string) (string, bool) {
	t.Helper()
	raw, _ := json.Marshal(text)
	result, truncated := validate("r", output("3", string(raw)))
	if result.Error != nil {
		t.Fatalf("inválido: %+v", result)
	}
	return *result.Justification, truncated
}

func TestTopeDelEsquema_SeRecortaEnElUltimoFinDeOracion(t *testing.T) {
	first := "La película tiene una actuación excelente y un guion muy sólido que la sostiene."
	text := first + " Además el ritmo es algo lento en la parte central de la historia"
	if n := utf8.RuneCountInString(text); n < provider.MaxJustificationChars {
		t.Fatalf("el caso de test mide %d runas", n)
	}
	got, truncated := justification(t, text)
	if got != first || !truncated {
		t.Fatalf("got %q (truncated=%v)", got, truncated)
	}
}

func TestTopeDelEsquema_SinFinDeOracionSeRecortaEnUnEspacioConPuntosSuspensivos(t *testing.T) {
	text := strings.Repeat("palabra, ", 14) // 126 runas con el espacio final, sin ningún . ! ?
	got, truncated := justification(t, text)
	if !truncated || !strings.HasSuffix(got, "palabra…") || strings.Contains(got, ",…") {
		t.Fatalf("got %q (truncated=%v)", got, truncated)
	}
	if n := utf8.RuneCountInString(got); n >= provider.MaxJustificationChars {
		t.Fatalf("largo %d", n)
	}
}

func TestTopeDelEsquema_UnFinDeOracionEnLaPrimeraMitadNoAlcanza(t *testing.T) {
	text := "Bien." + strings.Repeat(" palabra", 16) // el punto está al principio
	got, _ := justification(t, text)
	if !strings.HasSuffix(got, "palabra…") {
		t.Fatalf("got %q", got)
	}
}

func TestTopeDelEsquema_TextoQueNoLlegaAlTopeQuedaIgual(t *testing.T) {
	text := strings.Repeat("a", provider.MaxJustificationChars-10) + " fin sin punto"
	for _, tc := range []string{
		"Elogia la actuación pero critica el guion",       // corto, sin punto
		strings.Repeat("palabra ", 14) + "termina bien.",  // largo, con punto
		strings.Repeat("palabra ", 14) + "termina bien!",  // largo, con !
		strings.Repeat("palabra ", 14) + "¿termina bien?", // largo, con ?
		text[:provider.MaxJustificationChars-1],           // un carácter menos que el tope
	} {
		got, truncated := justification(t, tc)
		if got != strings.TrimSpace(tc) || truncated {
			t.Fatalf("%q: got %q (truncated=%v)", tc, got, truncated)
		}
	}
}

func TestTopeDelEsquema_UnaSolaPalabraLargaNoSeToca(t *testing.T) {
	text := strings.Repeat("x", provider.MaxJustificationChars+5)
	got, truncated := justification(t, text)
	if got != text || truncated {
		t.Fatalf("got %q (truncated=%v)", got, truncated)
	}
}

func TestJustificacionDelModeloLocalPasaSinCambios(t *testing.T) {
	// La justificación fija del modelo local tiene que pasar la validación tal cual: si
	// se recortara o invalidara, el sanitizer borraría la reseña (06 §3).
	got, truncated := justification(t, provider.LocalJustification)
	if got != provider.LocalJustification || truncated {
		t.Fatalf("got %q (truncated=%v)", got, truncated)
	}
}
