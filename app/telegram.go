package app

import (
	"crypto/rand"
	"math/big"
	"net/http"
	"strconv"
	"time"
)

// pairing is the code that shows which chat is the owner's. Anyone can write to a bot.
type pairing struct {
	code string
	end  time.Time
}

// telegramCode gives the code to send to the bot. It stays the same for an hour.
func (a *App) telegramCode(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if now.After(a.pairing.end) {
		n, err := rand.Int(rand.Reader, big.NewInt(900_000))
		if err != nil {
			return nil, err
		}
		a.pairing.code = strconv.FormatInt(n.Int64()+100_000, 10)
	}
	a.pairing.end = now.Add(time.Hour)
	return map[string]string{"code": a.pairing.code}, nil
}
