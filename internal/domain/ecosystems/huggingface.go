package ecosystems

import "github.com/ANicholasson/sweep-cli/internal/domain"

func init() {
	add(domain.Ecosystem{
		Name: "Hugging Face",
		Rules: []domain.Rule{
			{
				Kind:   domain.Models,
				Reason: "Hugging Face downloads the model again the next time it is loaded.",
				Where: domain.InSharedCache{
					Linux:   ".cache/huggingface/hub",
					MacOS:   ".cache/huggingface/hub",
					Windows: ".cache/huggingface/hub",
					Split:   true,
					Prefix:  "models--",
				},
			},
		},
	})
}
