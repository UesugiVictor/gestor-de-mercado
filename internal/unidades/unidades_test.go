package unidades

import "testing"

func TestNormalizar(t *testing.T) {
	casos := map[string]string{
		"KG": "kg", " Kg ": "kg", "UN": "un", "": "un", "UND": "un",
		"L": "L", "l": "L", "LT": "L", "ML": "ml", "G": "g", "GR": "g",
		"PCT": "pct", "Cx": "cx",
	}
	for entrada, esperado := range casos {
		if got := Normalizar(entrada); got != esperado {
			t.Errorf("Normalizar(%q) = %q, esperado %q", entrada, got, esperado)
		}
	}
}

func TestBase(t *testing.T) {
	if u, f := Base("g"); u != "kg" || f != 1000 {
		t.Errorf("g → %s ×%v", u, f)
	}
	if u, f := Base("ml"); u != "L" || f != 1000 {
		t.Errorf("ml → %s ×%v", u, f)
	}
	if u, f := Base("kg"); u != "kg" || f != 1 {
		t.Errorf("kg → %s ×%v", u, f)
	}
}
