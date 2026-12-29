package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/genai"
)

// VertexProposer calls Gemini on Vertex AI using the official Google Gen AI SDK for Go
// authenticated exclusively via Application Default Credentials (R-AI1, R-AI2).
type VertexProposer struct {
	client *genai.Client
	model  string
}

// NewVertexProposer creates a Vertex AI Gemini proposer using ADC (no API keys).
func NewVertexProposer(ctx context.Context, project, location, model string) (*VertexProposer, error) {
	project = strings.TrimSpace(project)
	if project == "" {
		return nil, fmt.Errorf("vertex ai project is required")
	}
	location = strings.TrimSpace(location)
	if location == "" {
		location = DefaultLocation
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = DefaultModel
	}

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  project,
		Location: location,
	})
	if err != nil {
		return nil, fmt.Errorf("create vertex ai genai client: %w", err)
	}
	return &VertexProposer{
		client: client,
		model:  model,
	}, nil
}

// ModelName returns the configured Vertex AI Gemini model ID.
func (v *VertexProposer) ModelName() string {
	return v.model
}

// Propose sends the delimited prompt to Vertex AI with structured JSON Schema output (R-AI2, R-AI5, R-AI6).
func (v *VertexProposer) Propose(ctx context.Context, input Context, validationErrors []string) (RawResult, error) {
	promptText := BuildUserPrompt(input, validationErrors)
	// Gemini 3.8 Flash deprecates/ignores temperature, top_p, and top_k (D-W11-3).
	// Use ThinkingLevel=LOW (MINIMAL is rejected) plus ResponseJsonSchema for disciplined, fast output.
	cfg := &genai.GenerateContentConfig{
		SystemInstruction:  genai.NewContentFromText(SystemPrompt, genai.RoleUser),
		ThinkingConfig:     &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelLow},
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: ResponseJSONSchema(),
	}

	resp, err := v.client.Models.GenerateContent(ctx, v.model, genai.Text(promptText), cfg)
	if err != nil {
		return RawResult{Model: v.model}, fmt.Errorf("vertex ai generate content: %w", err)
	}

	var usage Usage
	if resp != nil && resp.UsageMetadata != nil {
		usage = Usage{
			PromptTokens:     resp.UsageMetadata.PromptTokenCount,
			CandidatesTokens: resp.UsageMetadata.CandidatesTokenCount,
			ThoughtsTokens:   resp.UsageMetadata.ThoughtsTokenCount,
			TotalTokens:      resp.UsageMetadata.TotalTokenCount,
		}
	}

	rawText := strings.TrimSpace(resp.Text())
	if rawText == "" {
		return RawResult{Model: v.model, Usage: usage}, fmt.Errorf("vertex ai returned empty response")
	}

	var out ProposalOutput
	if err := json.Unmarshal([]byte(rawText), &out); err != nil {
		return RawResult{Model: v.model, Usage: usage}, fmt.Errorf("parse structured json output: %w", err)
	}
	return RawResult{
		Output: out,
		Model:  v.model,
		Usage:  usage,
	}, nil
}
