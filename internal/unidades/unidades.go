// Package unidades define o vocabulário canônico de unidades do app. Toda unidade que
// entra (SEFAZ, HTML colado, editor) passa por Normalizar: "KG", "Kg" e "kg" precisam ser
// a mesma coisa, senão o histórico de preços mistura bases e a view não converte g→kg.
package unidades

import "strings"

// Canônicas: un, kg, g, L, ml. Outras unidades de embalagem da SEFAZ (pct, cx, fd, bd…)
// passam em minúsculas, sem conversão.
var sinonimos = map[string]string{
	"":        "un",
	"un":      "un",
	"und":     "un",
	"unid":    "un",
	"unidade": "un",
	"u":       "un",
	"kg":      "kg",
	"kgs":     "kg",
	"quilo":   "kg",
	"g":       "g",
	"gr":      "g",
	"grs":     "g",
	"l":       "L",
	"lt":      "L",
	"lts":     "L",
	"litro":   "L",
	"ml":      "ml",
}

// Normalizar devolve a unidade canônica (un/kg/g/L/ml) ou a unidade original em minúsculas.
func Normalizar(s string) string {
	k := strings.ToLower(strings.TrimSpace(s))
	if c, ok := sinonimos[k]; ok {
		return c
	}
	return k
}

// Base devolve a unidade-base de comparação de preço e o fator multiplicador do preço
// unitário: g → (kg, 1000), ml → (L, 1000); demais → (própria, 1).
func Base(canonica string) (string, float64) {
	switch canonica {
	case "g":
		return "kg", 1000
	case "ml":
		return "L", 1000
	}
	return canonica, 1
}
