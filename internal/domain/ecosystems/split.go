package ecosystems

import "github.com/ANicholasson/sweep-cli/internal/domain"

func init() {
	add(domain.Ecosystem{
		Name: "Models",
		Rules: []domain.Rule{
			{
				Kind:   domain.Models,
				Reason: "Each model can be fetched again, and the ones left in place stay.",
				Where: domain.InSharedCache{
					Linux:   ".cache/models",
					MacOS:   ".cache/models",
					Windows: "AppData/Local/models",
					Split:   true,
				},
			},
		},
	})
}
