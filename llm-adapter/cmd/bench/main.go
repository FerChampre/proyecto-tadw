// Comando bench: mide el llm-adapter contra reseñas reales del dataset (plan §5).
//
// Le pega al adaptador por HTTP en lotes de -batch reseñas, de a -concurrency pedidos
// por vez (el sanitizer manda de a uno), e informa latencia, tiempo total, salidas
// inválidas y, con -sample rated, la coherencia con la nota real (spec §6, §7).
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Comentarios basura: los mismos que el sanitizer no le manda al LLM (06 §3, regla 4).
var spam = map[string]bool{
	"": true, "...": true, "???": true, "1234": true, "none": true, "ok": true,
	"no comment": true, "idk": true, "asdf": true, "nice": true, "good": true,
	"movie": true, "asdfghjkl": true, "n/a": true, "test": true,
}

var ratingText = regexp.MustCompile(`^[1-5]$`)

// LLMWorkload es la cantidad de reseñas que el sanitizer le manda al LLM (spec §6).
const LLMWorkload = 2139

type review struct {
	ID      string
	Text    string
	Rating  int // 0 si no tiene una nota válida
	needLLM bool
}

type result struct {
	ID     string  `json:"id"`
	Rating *int    `json:"rating"`
	Error  *string `json:"error"`
}

func main() {
	url := flag.String("url", "http://llm-adapter:8000", "URL base del llm-adapter")
	dataset := flag.String("dataset", "/data/reviews.json.gz", "reviews.json.gz del dataset")
	sample := flag.String("sample", "llm", "llm: reseñas que van al LLM; rated: reseñas con nota válida")
	n := flag.Int("n", 0, "cantidad de reseñas, elegidas al azar con -seed (0: todas)")
	seed := flag.Uint64("seed", 2026, "semilla de la muestra")
	batch := flag.Int("batch", 20, "reseñas por pedido (LLM_BATCH_SIZE)")
	concurrency := flag.Int("concurrency", 1, "pedidos en curso a la vez")
	label := flag.String("label", "", "nombre de la corrida, para el resumen JSON")
	flag.Parse()

	reviews, err := load(*dataset, *sample)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if *n > 0 && *n < len(reviews) {
		rng := rand.New(rand.NewPCG(*seed, *seed))
		rng.Shuffle(len(reviews), func(i, j int) { reviews[i], reviews[j] = reviews[j], reviews[i] })
		reviews = reviews[:*n]
	}
	if err := waitReady(*url); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	report := runBench(*url, reviews, *batch, *concurrency)
	report.Label, report.Sample = *label, *sample
	report.print(os.Stdout)
}

// load lee el dataset (una reseña JSON por línea) y elige la muestra.
func load(path, sample string) ([]review, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	var reviews []review
	scanner := bufio.NewScanner(gz)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		var doc struct {
			ID struct {
				Oid string `json:"$oid"`
			} `json:"_id"`
			Rating  json.RawMessage `json:"rating"`
			Comment *string         `json:"comment"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &doc); err != nil {
			return nil, err
		}
		if doc.Comment == nil || spam[strings.ToLower(strings.TrimSpace(*doc.Comment))] {
			continue // sin texto útil: el sanitizer no la manda al LLM
		}
		r := review{ID: doc.ID.Oid, Text: *doc.Comment, Rating: intRating(doc.Rating)}
		r.needLLM = r.Rating == 0 && !textRating(doc.Rating)
		if (sample == "llm" && r.needLLM) || (sample == "rated" && r.Rating != 0) {
			reviews = append(reviews, r)
		}
	}
	if sample != "llm" && sample != "rated" {
		return nil, fmt.Errorf("-sample desconocido: %s", sample)
	}
	return reviews, scanner.Err()
}

// intRating devuelve la nota si es un entero JSON 1..5, o 0.
func intRating(raw json.RawMessage) int {
	text := bytes.TrimSpace(raw)
	if len(text) == 1 && text[0] >= '1' && text[0] <= '5' {
		return int(text[0] - '0')
	}
	return 0
}

// textRating: un "4" en texto no va al LLM, lo convierte el sanitizer (06 §2.8).
func textRating(raw json.RawMessage) bool {
	var text string
	return json.Unmarshal(raw, &text) == nil && ratingText.MatchString(strings.TrimSpace(text))
}

func waitReady(url string) error {
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("el llm-adapter no respondió /health en %s", url)
}

type report struct {
	Label        string  `json:"label"`
	Sample       string  `json:"sample"`
	Reviews      int     `json:"reviews"`
	Requests     int     `json:"requests"`
	TotalS       float64 `json:"total_s"`
	PerReviewS   float64 `json:"per_review_s"`
	Projected    float64 `json:"projected_2139_s"`
	MedianS      float64 `json:"latency_median_s"`
	P95S         float64 `json:"latency_p95_s"`
	MaxS         float64 `json:"latency_max_s"`
	FirstS       float64 `json:"latency_first_s"`
	Status503    int     `json:"status_503"`
	InvalidPct   float64 `json:"invalid_pct"`
	Compared     int     `json:"compared"`
	ExactPct     float64 `json:"exact_pct"`
	WithinOnePct float64 `json:"within_one_pct"`
	MAE          float64 `json:"mae"`
}

// runBench manda los lotes y junta las métricas.
func runBench(url string, reviews []review, batch, concurrency int) report {
	client := &http.Client{Timeout: 5 * time.Minute}
	type outcome struct {
		latency time.Duration
		results []result
		retries int
	}
	batches := make([][]review, 0, len(reviews)/batch+1)
	for lo := 0; lo < len(reviews); lo += batch {
		batches = append(batches, reviews[lo:min(lo+batch, len(reviews))])
	}
	outcomes := make([]outcome, len(batches))
	next := make(chan int)
	var wg sync.WaitGroup

	start := time.Now()
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				for {
					t0 := time.Now()
					results, status, err := post(client, url, batches[i])
					if err != nil {
						fmt.Fprintln(os.Stderr, "error:", err)
						os.Exit(1)
					}
					if status == http.StatusServiceUnavailable {
						outcomes[i].retries++ // como el sanitizer: ante 503 se reintenta
						time.Sleep(time.Second)
						continue
					}
					outcomes[i].latency, outcomes[i].results = time.Since(t0), results
					break
				}
			}
		}()
	}
	for i := range batches {
		next <- i
	}
	close(next)
	wg.Wait()
	total := time.Since(start)

	r := report{Reviews: len(reviews), Requests: len(batches), TotalS: total.Seconds()}
	r.PerReviewS = r.TotalS / float64(r.Reviews)
	r.Projected = r.PerReviewS * LLMWorkload
	latencies := make([]float64, len(outcomes))
	byID := make(map[string]int, len(reviews))
	for _, rv := range reviews {
		byID[rv.ID] = rv.Rating
	}
	invalid, absErr := 0, 0.0
	exact, within := 0, 0
	for i, o := range outcomes {
		latencies[i] = o.latency.Seconds()
		r.Status503 += o.retries
		for _, res := range o.results {
			if res.Error != nil || res.Rating == nil {
				invalid++
				continue
			}
			if real := byID[res.ID]; real != 0 {
				diff := math.Abs(float64(*res.Rating - real))
				r.Compared++
				absErr += diff
				if diff == 0 {
					exact++
				}
				if diff <= 1 {
					within++
				}
			}
		}
	}
	r.FirstS = latencies[0]
	slices.Sort(latencies)
	r.MedianS = latencies[len(latencies)/2]
	r.P95S = latencies[int(math.Ceil(0.95*float64(len(latencies))))-1]
	r.MaxS = latencies[len(latencies)-1]
	r.InvalidPct = 100 * float64(invalid) / float64(r.Reviews)
	if r.Compared > 0 {
		r.ExactPct = 100 * float64(exact) / float64(r.Compared)
		r.WithinOnePct = 100 * float64(within) / float64(r.Compared)
		r.MAE = absErr / float64(r.Compared)
	}
	return r
}

func post(client *http.Client, url string, batch []review) ([]result, int, error) {
	items := make([]map[string]string, len(batch))
	for i, rv := range batch {
		items[i] = map[string]string{"id": rv.ID, "text": rv.Text}
	}
	body, _ := json.Marshal(map[string]any{"items": items})
	resp, err := client.Post(url+"/v1/rating-inference", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusServiceUnavailable {
		return nil, resp.StatusCode, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("status %d: %s", resp.StatusCode, payload)
	}
	var parsed struct {
		Items []result `json:"items"`
	}
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, resp.StatusCode, err
	}
	if len(parsed.Items) != len(batch) {
		return nil, resp.StatusCode, fmt.Errorf("se pidieron %d y volvieron %d", len(batch), len(parsed.Items))
	}
	return parsed.Items, resp.StatusCode, nil
}

func (r report) print(w io.Writer) {
	fmt.Fprintf(w, "reseñas %d en %d pedidos: %.1f s (%.3f s/reseña; proyección a %d: %.1f min)\n",
		r.Reviews, r.Requests, r.TotalS, r.PerReviewS, LLMWorkload, r.Projected/60)
	fmt.Fprintf(w, "latencia por pedido: primero %.2f s, mediana %.2f s, p95 %.2f s, máx %.2f s; 503: %d\n",
		r.FirstS, r.MedianS, r.P95S, r.MaxS, r.Status503)
	fmt.Fprintf(w, "inválidos: %.2f %%\n", r.InvalidPct)
	if r.Compared > 0 {
		fmt.Fprintf(w, "contra la nota real (%d): exacta %.1f %%, a ±1 %.1f %%, error absoluto medio %.2f\n",
			r.Compared, r.ExactPct, r.WithinOnePct, r.MAE)
	}
	line, _ := json.Marshal(r)
	fmt.Fprintf(w, "JSON %s\n", line)
}
