package main

import (
	"context"
	"encoding/json"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/joho/godotenv"
)

// ConfigManager handles thread-safe configuration
type ConfigManager struct {
	mu           sync.RWMutex
	apiKey       string
	geminiAPIKey string
	port         string
}

func NewConfigManager() *ConfigManager {
	return &ConfigManager{
		apiKey:       os.Getenv("API_KEY"),
		geminiAPIKey: os.Getenv("GEMINI_API_KEY"),
		port:         getEnv("PORT", "8080"),
	}
}

func (cm *ConfigManager) GetAPIKey() string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.apiKey
}

func (cm *ConfigManager) SetAPIKey(key string) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.apiKey = key
}

func (cm *ConfigManager) GetGeminiAPIKey() string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.geminiAPIKey
}

func (cm *ConfigManager) GetPort() string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.port
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

var (
	cfgManager *ConfigManager
	logger     *slog.Logger
)

const MaxImages = 25
const timeout = 300
const maxUploadMemory = 30 << 20 // 30 MB

func main() {
	if cfgManager.GetGeminiAPIKey() == "" {
		logger.Error("Critical configuration missing or Gemini client failed to initialize. Exiting.")
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", indexHandler)
	mux.HandleFunc("/analyze", authMiddleware(analyzeHandler))
	mux.HandleFunc("/config", authMiddleware(configHandler))

	// Wrap mux with security middleware
	handler := securityHeadersMiddleware(mux)

	port := cfgManager.GetPort()
	srv := &http.Server{
		Addr:    ":" + port,
		Handler: handler,
		// Good practice: Set timeouts
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 300 * time.Second, // Long timeout for large file processing
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		logger.Info("Server starting", "port", port)
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			logger.Error("Server failed to start", "error", err)
			os.Exit(1)
		}
	}()

	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	<-c
	logger.Info("Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), timeout*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("Server shutdown failed", "error", err)
		os.Exit(1)
	}
	logger.Info("Server gracefully stopped")
}

func init() {
	// Initialize structured logger
	logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := godotenv.Overload(); err != nil {
		logger.Warn("No .env file found", "error", err)
	}

	cfgManager = NewConfigManager()

	if cfgManager.GetGeminiAPIKey() == "" {
		logger.Error("GEMINI_API_KEY environment variable not set. Application will not function correctly.")
		return
	}
}

// Middleware to add security headers
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

// Middleware to check for API Key
func authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apiKey := r.Header.Get("X-API-Key")
		if apiKey == "" {
			apiKey = r.URL.Query().Get("api_key")
		}

		logger.Info("Received request", "method", r.Method, "path", r.URL.Path)
		if apiKey != cfgManager.GetAPIKey() {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			logger.Warn("Unauthorized access attempt", "ip", r.RemoteAddr)
			return
		}
		next(w, r)
	}
}

func indexHandler(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/index.html")
	if err != nil {
		logger.Error("Template parsing error", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	tmpl.Execute(w, nil)
}

func analyzeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseMultipartForm(maxUploadMemory); err != nil {
		logger.Error("Error parsing form", "error", err)
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	file, handler, err := r.FormFile("document")
	if err != nil {
		logger.Error("Error retrieving file", "error", err)
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	defer file.Close()

	inputText := r.FormValue("input_text")
	logger.Info("Received file for analysis", "filename", handler.Filename, "size", handler.Size)

	ctx, cancel := context.WithTimeout(r.Context(), timeout*time.Second)
	defer cancel()

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		logger.Error("Error reading file", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	var pdfBytes []byte
	ext := strings.ToLower(filepath.Ext(handler.Filename))

	switch ext {
	case ".docx":
		pdfBytes, err = ConvertDocxToPdf(ctx, cfgManager.GetAPIKey(), fileBytes)
		if err != nil {
			logger.Error("ConvertDocxToPdf error", "error", err)
			http.Error(w, "Error processing document", http.StatusInternalServerError)
			return
		}
	case ".pdf":
		pdfBytes = fileBytes
	default:
		http.Error(w, "Unsupported file type", http.StatusBadRequest)
		return
	}

	imageBytesList, err := ConvertPdfToImages(ctx, cfgManager.GetAPIKey(), pdfBytes)
	if err != nil {
		logger.Error("ConvertPdfToImages error", "error", err)
		http.Error(w, "Error processing PDF", http.StatusInternalServerError)
		return
	}

	logger.Info("Images extracted from PDF", "count", len(imageBytesList))

	// Parallel processing of images
	type result struct {
		index int
		data  []byte
		err   error
	}

	numImages := len(imageBytesList)
	if numImages > MaxImages {
		logger.Warn("Truncating image list", "total", numImages, "limit", MaxImages)
		numImages = MaxImages
		imageBytesList = imageBytesList[:MaxImages]
	}

	results := make([]result, numImages)
	var wg sync.WaitGroup
	sem := make(chan struct{}, MaxImages) // Limit to MaxImages concurrent requests

	for i, img := range imageBytesList {
		wg.Add(1)
		go func(idx int, imgBytes []byte) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			// Check context before work
			if ctx.Err() != nil {
				results[idx] = result{index: idx, err: ctx.Err()}
				return
			}

			resp, err := GeminiCall(ctx, imgBytes, inputText)
			results[idx] = result{index: idx, data: resp, err: err}
		}(i, img)
	}

	wg.Wait()

	// Collect results in order
	var generatedImages [][]byte
	for _, res := range results {
		if res.err != nil {
			logger.Error("Gemini analysis error", "image_index", res.index, "error", res.err)
			http.Error(w, "Error analyzing content", http.StatusInternalServerError)
			return
		}
		generatedImages = append(generatedImages, res.data)
	}

	finalPdfBytes, err := ConvertImagesToPdf(ctx, cfgManager.GetAPIKey(), generatedImages)
	if err != nil {
		logger.Error("ConvertImagesToPdf error", "error", err)
		http.Error(w, "Error generating final PDF", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "attachment; filename=\"processed_document.pdf\"")
	w.Write(finalPdfBytes)
}

func configHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	newKey := r.FormValue("new_api_key")
	if newKey == "" {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	cfgManager.SetAPIKey(newKey)
	logger.Info("API Key updated via config handler")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "success", "message": "API Key updated"})
}
