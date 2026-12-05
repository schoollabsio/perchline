package atc

import "strings"

// pricePoint is the per-token price (USD) for a model's input and output.
type pricePoint struct {
	Input  float64
	Output float64
}

// modelPrices is an approximate public list-price table (USD per token).
// Prices are rounded and change frequently; providers adjust them often.
// This is a planning aid, not an invoice. Unknown models cost $0.
var modelPrices = map[string]pricePoint{
	"anthropic/claude-sonnet-4-6": {Input: 3e-6, Output: 15e-6},
	"anthropic/claude-haiku-4-5":  {Input: 0.8e-6, Output: 4e-6},
	"anthropic/claude-3-5-sonnet": {Input: 3e-6, Output: 15e-6},
	"anthropic/claude-3-haiku":    {Input: 0.25e-6, Output: 1.25e-6},
	"anthropic/claude-3-opus":     {Input: 15e-6, Output: 75e-6},
	"anthropic/claude-3-sonnet":   {Input: 3e-6, Output: 15e-6},
	"openai/gpt-4o":               {Input: 2.5e-6, Output: 10e-6},
	"openai/gpt-4o-mini":          {Input: 0.15e-6, Output: 0.6e-6},
	"openai/gpt-4-turbo":          {Input: 10e-6, Output: 30e-6},
	"openai/gpt-4":                {Input: 30e-6, Output: 60e-6},
	"google/gemini-pro":           {Input: 0.5e-6, Output: 1.5e-6},
	"google/gemini-1.5-pro":       {Input: 1.25e-6, Output: 5e-6},
	"google/gemini-1.5-flash":     {Input: 0.075e-6, Output: 0.3e-6},
}

// estimateCost returns the estimated USD cost of a run given the model and
// token counts. It is case-insensitive and tolerant of surrounding space.
// Models absent from the table cost $0.
func estimateCost(model string, in, out int) float64 {
	key := strings.ToLower(strings.TrimSpace(model))
	pp, ok := modelPrices[key]
	if !ok {
		return 0
	}
	return float64(in)*pp.Input + float64(out)*pp.Output
}
