package store

import (
	"context"
	"log"
	"time"
)

func (s *Store) StartExpiration(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			removed := s.DeleteExpired()
			if removed > 0 {
				log.Printf("Removed %d expired keys", removed)
			}

		case <-ctx.Done():
			return
		}
	}
}
