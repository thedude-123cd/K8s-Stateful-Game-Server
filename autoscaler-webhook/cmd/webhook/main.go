// Command webhook exposes the Agones FleetAutoscaler HTTP Webhook (/scale) and /healthz on :8000.
package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/stateful-gameserver-k8s/autoscaler-webhook/internal/scaler"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	pred := scaler.NewPredictor(scaler.DefaultConfig())

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/scale", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var review scaler.FleetAutoscaleReview
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&review); err != nil {
			http.Error(w, "invalid review payload", http.StatusBadRequest)
			return
		}
		if review.Request == nil {
			http.Error(w, "missing request field", http.StatusBadRequest)
			return
		}
		review.Response = pred.Evaluate(review.Request, time.Now())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(review)
	})

	addr := ":8000"
	if v := os.Getenv("LISTEN_ADDR"); v != "" {
		addr = v
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	logger.Info("autoscaler webhook starting", "addr", addr, "uid", os.Getuid())
	if err := srv.ListenAndServe(); err != nil {
		logger.Error("autoscaler webhook stopped", "err", err)
		os.Exit(1)
	}
}
