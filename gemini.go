package main

import (
	"context"
	"fmt"
	"log"

	"google.golang.org/genai"
)

// GeminiCall processes an image with the Gemini API.
func GeminiCall(ctx context.Context, image []byte, text string) ([]byte, error) {
	api := getEnv("GEMINI_API_KEY", cfgManager.GetGeminiAPIKey())
	cClientConfig := &genai.ClientConfig{
		APIKey: api,
	}
	var model = "gemini-3-pro-image-preview"
	client, err := genai.NewClient(ctx, cClientConfig)
	if err != nil {
		log.Fatal(err)
	}

	contents := []*genai.Content{
		{
			Role: "user",
			Parts: []*genai.Part{
				genai.NewPartFromText("Modifica l'immagine fornita, che è un modulo burocratico. Compila tutti i campi del modulo utilizzando i seguenti dati, se forniti nel testo. Se non vengono forniti dati specifici, compila i campi con informazioni casuali, ma realistiche e complete, adatte a un modulo di questo tipo. i dati forniti dall'utente sono: " + text),
				genai.NewPartFromBytes(image, "image/png"),
			},
		},
	}

	config := &genai.GenerateContentConfig{}

	// Iterate over the stream
	for resp, err := range client.Models.GenerateContentStream(ctx, model, contents, config) {
		if err != nil {
			return nil, err
		}

		if resp == nil {
			continue
		}

		for _, cand := range resp.Candidates {
			if cand == nil || cand.Content == nil {
				continue
			}

			for _, part := range cand.Content.Parts {
				if part == nil {
					continue
				}

				// ✅ Controlla se InlineData esiste prima di accedervi
				if part.InlineData != nil && part.InlineData.Data != nil {
					return part.InlineData.Data, nil
				}
			}
		}
	}

	return nil, fmt.Errorf("no image generated or found in response")
}
