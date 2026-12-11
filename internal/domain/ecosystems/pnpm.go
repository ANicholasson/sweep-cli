package ecosystems

import "github.com/ANicholasson/sweep-cli/internal/domain"

func init() {
	add(domain.Ecosystem{
		Name: "pnpm",
		Rules: []domain.Rule{
			{
				Kind:   domain.Cache,
				Reason: "pnpm downloads again whatever a later install needs.",
				Where: domain.InSharedCache{
					Linux:   ".local/share/pnpm/store",
					MacOS:   "Library/pnpm/store",
					Windows: "AppData/Local/pnpm/store",
				},
			},
		},
	})
}
