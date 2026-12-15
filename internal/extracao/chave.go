package extracao

import "regexp"

// CodigoUFMG é o código IBGE de Minas Gerais: os 2 primeiros dígitos da chave de acesso.
const CodigoUFMG = "31"

// reDigitos acha corridas de dígitos inteiras: uma janela de 44 dentro de um número maior
// (ex.: chave colada com o protocolo) não pode virar chave por acaso.
var reDigitos = regexp.MustCompile(`\d+`)

// ChaveValida confere se a chave de acesso (NF-e/NFC-e) tem exatamente 44 dígitos e o
// 44º confere com o DV módulo 11 dos 43 primeiros. Sem isso, um dígito trocado na
// digitação consultaria (e gravaria para dedup) uma nota que não existe.
func ChaveValida(chave string) bool {
	if len(chave) != 44 {
		return false
	}
	for i := 0; i < 44; i++ {
		if chave[i] < '0' || chave[i] > '9' {
			return false
		}
	}
	return chave[43]-'0' == dvChave(chave[:43])
}

// dvChave calcula o DV módulo 11 da chave: pesos 2..9 ciclando da direita para a
// esquerda; resto < 2 → 0, senão 11 − resto. base deve ter só dígitos.
func dvChave(base string) byte {
	soma, peso := 0, 2
	for i := len(base) - 1; i >= 0; i-- {
		soma += int(base[i]-'0') * peso
		peso++
		if peso > 9 {
			peso = 2
		}
	}
	resto := soma % 11
	if resto < 2 {
		return 0
	}
	return byte(11 - resto)
}

// UFDaChave devolve o código IBGE da UF emitente (2 primeiros dígitos; "31" = MG),
// ou "" se a chave não tem 44 caracteres.
func UFDaChave(chave string) string {
	if len(chave) != 44 {
		return ""
	}
	return chave[:2]
}

// chaveNoTexto devolve a primeira corrida de exatamente 44 dígitos com DV válido.
// Outras sequências longas (protocolo, CNPJ+IE colados) não passam no DV e são ignoradas.
func chaveNoTexto(texto string) string {
	for _, m := range reDigitos.FindAllString(texto, -1) {
		if len(m) == 44 && ChaveValida(m) {
			return m
		}
	}
	return ""
}
