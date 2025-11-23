package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

// Global HTTP client for connection pooling
var httpClient = &http.Client{
	Timeout: 60 * time.Second,
}

func getConverterBaseURL() string {
	url := os.Getenv("CONVERTER_SERVICE_URL")
	if url == "" {
		return "https://pdftools.nucleoautogenerativo.it"
	}
	return strings.TrimRight(url, "/")
}

// ConvertDocxToPdf sends a DOCX file to an external service to convert it to PDF.
func ConvertDocxToPdf(ctx context.Context, apiKey string, docxData []byte) ([]byte, error) {
	url := fmt.Sprintf("%s/api/v1/convert/file/pdf", getConverterBaseURL())

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Add file
	part, err := writer.CreateFormFile("fileInput", "document.docx")
	if err != nil {
		return nil, fmt.Errorf("failed to create form file: %w", err)
	}
	if _, err := io.Copy(part, bytes.NewReader(docxData)); err != nil {
		return nil, fmt.Errorf("failed to copy file data: %w", err)
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("failed to close writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-API-Key", apiKey) // Assuming X-API-Key, change if needed

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("conversion failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return io.ReadAll(resp.Body)
}

// ConvertPdfToImages sends a PDF file to an external service to convert it to images at 500 DPI.
// Returns a slice of byte slices (one for each image).
// This implementation assumes the API returns a ZIP file containing the images.
func ConvertPdfToImages(ctx context.Context, apiKey string, pdfData []byte) ([][]byte, error) {
	url := fmt.Sprintf("%s/api/v1/convert/pdf/img", getConverterBaseURL())

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Add file
	part, err := writer.CreateFormFile("fileInput", "document.pdf")
	if err != nil {
		return nil, fmt.Errorf("failed to create form file: %w", err)
	}
	if _, err := io.Copy(part, bytes.NewReader(pdfData)); err != nil {
		return nil, fmt.Errorf("failed to copy file data: %w", err)
	}

	// Add parameters
	if err := writer.WriteField("dpi", "500"); err != nil {
		return nil, fmt.Errorf("failed to write dpi field: %w", err)
	}

	if err := writer.WriteField("pageNumbers", "all"); err != nil {
		return nil, fmt.Errorf("failed to write pageNumbers field: %w", err)
	}

	if err := writer.WriteField("imageFormat", "png"); err != nil {
		return nil, fmt.Errorf("failed to write imageFormat field: %w", err)
	}

	if err := writer.WriteField("colorType", "color"); err != nil {
		return nil, fmt.Errorf("failed to write colorType field: %w", err)
	}

	if err := writer.WriteField("singleOrMultiple", "multiple"); err != nil {
		return nil, fmt.Errorf("failed to write singleOrMultiple field: %w", err)
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("failed to close writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-API-Key", apiKey)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("conversion failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	// The response should be a ZIP file containing images
	zipReader, err := zip.NewReader(bytes.NewReader(bodyBytes), int64(len(bodyBytes)))
	if err != nil {
		// Fallback: If it's not a zip, maybe it's a single image directly?
		// We can check the Content-Type header if needed, but for now let's just return the body as a single image
		// if zip reading fails, assuming the API might return a raw image if there's only one page.
		// However, explicit ZIP failure usually means we should handle it or error out.
		// Given the user prompt implied iteration, let's assume valid ZIP or error.
		return nil, fmt.Errorf("failed to read zip response: %w", err)
	}

	var images [][]byte
	for _, file := range zipReader.File {
		if file.FileInfo().IsDir() {
			continue
		}

		f, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("failed to open file in zip: %w", err)
		}

		imgBytes, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to read file in zip: %w", err)
		}

		images = append(images, imgBytes)
	}

	return images, nil
}

// ConvertImagesToPdf sends multiple images to an external service to convert them to a single PDF.
func ConvertImagesToPdf(ctx context.Context, apiKey string, images [][]byte) ([]byte, error) {
	url := fmt.Sprintf("%s/api/v1/convert/img/pdf", getConverterBaseURL())

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	for i, imgData := range images {
		// Add each image as a separate file part
		part, err := writer.CreateFormFile("fileInput", fmt.Sprintf("image_%d.png", i))
		if err != nil {
			return nil, fmt.Errorf("failed to create form file for image %d: %w", i, err)
		}
		if _, err := io.Copy(part, bytes.NewReader(imgData)); err != nil {
			return nil, fmt.Errorf("failed to copy image data for image %d: %w", i, err)
		}
	}

	if err := writer.WriteField("fitOption", "fillPage"); err != nil {
		return nil, fmt.Errorf("failed to write fitOption field: %w", err)
	}
	if err := writer.WriteField("colorType", "color"); err != nil {
		return nil, fmt.Errorf("failed to write colorType field: %w", err)
	}

	if err := writer.WriteField("autoRotate", "false"); err != nil {
		return nil, fmt.Errorf("failed to write autoRotate field: %w", err)
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("failed to close writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-API-Key", apiKey)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("conversion failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return io.ReadAll(resp.Body)
}
