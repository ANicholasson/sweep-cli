package ecosystems

import "github.com/ANicholasson/sweep-cli/internal/domain"

func init() {
	add(domain.Ecosystem{
		Name: "bun",
		Rules: []domain.Rule{
			{
				Kind:   domain.Cache,
				Reason: "bun downloads again whatever a later install needs.",
				Where: domain.InSharedCache{
					Linux:   ".bun/install/cache",
					MacOS:   ".bun/install/cache",
					Windows: ".bun/install/cache",
				},
			},
		},
	})
}
