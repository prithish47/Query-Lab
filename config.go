package main

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
)

type Report map[string]any

type Config struct {
	Scenario string `json:"scenario"`
	Strategy string `json:"strategy,omitempty"`
	Seed     int    `json:"seed,omitempty"`
	Rows     int    `json:"rows,omitempty"`
	Skew     int    `json:"skew,omitempty"`
	Stock    int    `json:"stock,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
	HoldMS   int    `json:"hold_ms,omitempty"`
}

var invalid = errors.New("invalid experiment settings")

func validate(c Config) error {
	if c.Scenario == "inventory" {
		if !slices.Contains([]int{1, 5, 20}, c.Stock) || c.Quantity < 1 || c.Quantity > c.Stock || !slices.Contains([]int{50, 200, 500}, c.HoldMS) || c.Strategy != "" || c.Seed != 0 || c.Rows != 0 || c.Skew != 0 {
			return invalid
		}
		return nil
	}
	if !slices.Contains([]string{"feed", "queue", "revenue"}, c.Scenario) ||
		!slices.Contains([]string{"tenant", "compound", "covering"}, c.Strategy) ||
		!slices.Contains([]int{10000, 50000, 200000}, c.Rows) ||
		!slices.Contains([]int{10, 50, 90}, c.Skew) || c.Seed < 1 || c.Seed > 999999 ||
		c.Stock != 0 || c.Quantity != 0 || c.HoldMS != 0 {
		return invalid
	}
	return nil
}

// Parse keys strictly, including duplicates, unknown fields and trailing values.
func readConfig(r io.Reader) (Config, error) {
	var cfg Config
	decoder := json.NewDecoder(r)
	if tok, err := decoder.Token(); err != nil || tok != json.Delim('{') {
		return cfg, invalid
	}
	fields := map[string]any{"scenario": &cfg.Scenario, "strategy": &cfg.Strategy, "rows": &cfg.Rows, "skew": &cfg.Skew, "seed": &cfg.Seed, "stock": &cfg.Stock, "quantity": &cfg.Quantity, "hold_ms": &cfg.HoldMS}
	count := 0
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || fields[key] == nil || decoder.Decode(fields[key]) != nil {
			return cfg, invalid
		}
		delete(fields, key)
		count++
	}
	if _, err := decoder.Token(); err != nil || decoder.Decode(new(any)) != io.EOF {
		return cfg, invalid
	}
	if (cfg.Scenario == "inventory" && count != 4) || (cfg.Scenario != "inventory" && count != 5) {
		return cfg, invalid
	}
	return cfg, validate(cfg)
}
