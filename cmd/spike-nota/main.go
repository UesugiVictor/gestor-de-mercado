// spike-nota valida o pipeline real (QR local → SEFAZ → parser) com uma foto de nota,
// ou valida o parser diretamente com o HTML da consulta (arquivo .html/.txt).
// Uso: go run ./cmd/spike-nota <foto|html> [saida.html]
// Ferramenta de desenvolvimento: não toca no banco do app.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"gestor/internal/extracao"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("uso: spike-nota <foto|html> [saida.html]")
		os.Exit(1)
	}
	dados, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Println("erro lendo arquivo:", err)
		os.Exit(1)
	}
	conteudo := string(dados)
	if strings.HasPrefix(strings.TrimSpace(conteudo), "<") {
		res, err := extracao.ParsearHTML(conteudo, "")
		if err != nil {
			fmt.Println("parse:", err)
			os.Exit(3)
		}
		imprimir(res)
		return
	}
	texto, err := extracao.DecodificarQR(dados)
	if err != nil {
		fmt.Println("QR:", err)
		os.Exit(2)
	}
	fmt.Println("QR payload:", texto)
	p, err := extracao.ParsearPayload(texto)
	if err != nil {
		fmt.Println("payload:", err)
		os.Exit(2)
	}
	fmt.Println("URL:", p.URL)
	fmt.Println("chave:", p.Chave)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, bruto, err := extracao.Consultar(ctx, p.URL)
	if len(os.Args) > 2 && bruto != "" {
		if e := os.WriteFile(os.Args[2], []byte(bruto), 0600); e != nil {
			fmt.Println("erro salvando html:", e)
		}
	}
	if err != nil {
		fmt.Println("SEFAZ/parse:", err)
		os.Exit(3)
	}
	imprimir(res)
}

func imprimir(res extracao.Resultado) {
	fmt.Printf("loja=%q data=%s pagamento=%s total_centavos=%d itens=%d\n", res.NomeLoja, res.Data, res.FormaPagamento, res.TotalCentavos, len(res.Itens))
	var soma int64
	for i, it := range res.Itens {
		soma += it.TotalCentavos
		if i < 8 {
			fmt.Printf("  %-32s qtd=%g %s unit=%d total=%d\n", it.Nome, it.Quantidade, it.Unidade, it.PrecoUnitarioCentavos, it.TotalCentavos)
		}
	}
	fmt.Println("  …")
	fmt.Printf("soma dos itens=%d (total da nota=%d)\n", soma, res.TotalCentavos)
}
