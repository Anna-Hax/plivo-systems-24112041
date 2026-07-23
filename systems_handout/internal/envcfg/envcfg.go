package envcfg

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	T0        float64
	DurationS float64
	DelayMS   float64
}

func Load() Config {
	return Config{
		T0:        parseFloat(os.Getenv("T0"), 0),
		DurationS: parseFloat(os.Getenv("DURATION_S"), 30),
		DelayMS:   parseFloat(os.Getenv("DELAY_MS"), 60),
	}
}

func (c Config) NumFrames() int {
	return int(c.DurationS * 1000 / 20)
}

func (c Config) T0Time() time.Time {
	whole := int64(c.T0)
	frac := c.T0 - float64(whole)
	return time.Unix(whole, int64(frac*1e9))
}

func parseFloat(s string, def float64) float64 {
	if s == "" {
		return def
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return def
	}
	return v
}
