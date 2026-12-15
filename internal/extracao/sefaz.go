package extracao

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// ErrDesafio: o portal exige desafio anti-bot (Cloudflare/captcha) que um HTTP puro não passa.
// Nesse caso o app oferece abrir no navegador (humano passa o desafio) e colar o HTML, ou manual.
var ErrDesafio = errors.New("a SEFAZ exige desafio anti-bot (Cloudflare/captcha)")

// NormalizarChave limpa separadores da chave de acesso impressa e valida os 44 dígitos.
func NormalizarChave(s string) (string, error) {
	d := reNaoDigito.ReplaceAllString(s, "")
	if len(d) != 44 {
		return "", fmt.Errorf("a chave de acesso tem 44 dígitos; vieram %d", len(d))
	}
	return d, nil
}

// URLConsultaMG monta a URL de consulta da NFC-e de MG a partir da chave (host confirmado
// no spike de 2026-12-14: o host antigo nfce.fazenda.mg.gov.br redireciona para este).
func URLConsultaMG(chave string) string {
	return "https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml?p=" + chave
}

// Consultar busca a consulta NFC-e na URL que veio no QR. Sem credenciais nenhuma;
// só dados públicos da nota. O HTML bruto volta junto para auditoria/reprocessamento.
func Consultar(ctx context.Context, url string) (Resultado, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return Resultado{}, "", err
	}
	resp, err := (&http.Client{Timeout: 45 * time.Second}).Do(req)
	if err != nil {
		return Resultado{}, "", fmt.Errorf("não consegui falar com a SEFAZ: %w", err)
	}
	defer resp.Body.Close()
	bruto, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Resultado{}, "", err
	}
	if resp.StatusCode != 200 {
		return Resultado{}, string(bruto), fmt.Errorf("a SEFAZ respondeu %d", resp.StatusCode)
	}
	res, err := ParsearHTML(string(bruto), url)
	return res, string(bruto), err
}

var (
	reDataHora = regexp.MustCompile(`(\d{2}/\d{2}/\d{4})[^\d]{0,8}(\d{2}:\d{2})?`)
	reEmissao  = regexp.MustCompile(`(?i)emiss[ãa]o[^0-9]{0,20}(\d{2}/\d{2}/\d{4})[^\d]{0,8}(\d{2}:\d{2})?`)
	reCNPJ     = regexp.MustCompile(`(?i)CNPJ:\s*([\d./-]+)`)
	reEAN      = regexp.MustCompile(`(?i)c[óo]digo:?\s*(\d{8,14})\b`)
	reValor    = regexp.MustCompile(`(?i)(?:valor total|total da nota|total \(r\$?\)|valor pago)[^0-9]{0,25}([\d.,]+)`)
)

// ParsearHTML extrai os itens da página de consulta da NFC-e. Cobre o layout de spans
// (#tabResult, família SP/MG) e tabelas com cabeçalho descritivo; se não achar itens,
// devolve erro e a importação cai no aviso + manual (decisão do usuário).
func ParsearHTML(html, origemURL string) (Resultado, error) {
	if pareceDesafio(html) {
		return Resultado{}, ErrDesafio
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return Resultado{}, err
	}
	var r Resultado
	if m := re44.FindString(html); m != "" {
		r.ChaveAcesso = m
	} else if p, err := ParsearPayload(origemURL); err == nil {
		r.ChaveAcesso = p.Chave
	}
	if s := doc.Find(".txtTopo").First().Text(); strings.TrimSpace(s) != "" {
		r.NomeLoja = strings.TrimSpace(s)
	} else if s := doc.Find("thead h4 b, thead th b, h4 b").First().Text(); strings.TrimSpace(s) != "" {
		// Layout MG real: nome da loja no <h4><b> do cabeçalho da primeira tabela.
		r.NomeLoja = strings.TrimSpace(s)
	} else {
		// Outros layouts: elemento imediatamente anterior à linha "CNPJ:".
		linhaCNPJ := doc.Find("div,span,p,h1,h2,h3,h4,td").FilterFunction(func(_ int, s *goquery.Selection) bool {
			return strings.HasPrefix(strings.TrimSpace(s.Text()), "CNPJ:")
		}).First()
		if linhaCNPJ.Length() > 0 {
			r.NomeLoja = strings.TrimSpace(linhaCNPJ.Prev().Text())
		}
	}
	// Data ancorada no rótulo de emissão quando existir: a primeira data solta do HTML
	// pode ser de outro campo e jogaria a compra no mês errado.
	if m := reEmissao.FindStringSubmatch(html); m != nil {
		r.Data = dataBRparaISO(m[1], m[2])
	} else if m := reDataHora.FindStringSubmatch(html); m != nil {
		r.Data = dataBRparaISO(m[1], m[2])
	}
	if m := reCNPJ.FindStringSubmatch(html); m != nil {
		r.CNPJ = reNaoDigito.ReplaceAllString(m[1], "")
	}
	// Forma de pagamento: "04 - Cartão de Débito" etc.
	doc.Find("div").FilterFunction(func(_ int, s *goquery.Selection) bool {
		return regexp.MustCompile(`^\d{2} - `).MatchString(strings.TrimSpace(s.Text()))
	}).First().Each(func(_ int, s *goquery.Selection) {
		t := strings.ToLower(s.Text())
		switch {
		case strings.Contains(t, "débito") || strings.Contains(t, "debito"):
			r.FormaPagamento = "débito"
		case strings.Contains(t, "crédito") || strings.Contains(t, "credito"):
			r.FormaPagamento = "crédito"
		case strings.Contains(t, "dinheiro"):
			r.FormaPagamento = "dinheiro"
		case strings.Contains(t, "pix"):
			r.FormaPagamento = "pix"
		case strings.Contains(t, "vale"):
			r.FormaPagamento = "vale"
		}
	})
	// Total: no layout MG real o resumo é um par label<strong> → valor<strong> em divs
	// irmãs; regex de texto livre falha porque as classes CSS ("col-lg-2") têm dígitos.
	doc.Find("strong").FilterFunction(func(_ int, s *goquery.Selection) bool {
		t := strings.TrimSpace(s.Text())
		return strings.HasPrefix(t, "Valor total R$") || strings.HasPrefix(t, "Valor pago R$")
	}).First().Each(func(_ int, s *goquery.Selection) {
		if v := strings.TrimSpace(s.Parent().Next().Text()); v != "" {
			r.TotalCentavos = centavosBR(v)
		}
	})
	if r.TotalCentavos == 0 {
		// Outros layouts: última ocorrência de "valor total/valor pago" no texto.
		if ms := reValor.FindAllStringSubmatch(html, -1); len(ms) > 0 {
			r.TotalCentavos = centavosBR(ms[len(ms)-1][1])
		}
	}

	// Layout 1: #tabResult com spans (txtTit / Qtde. / UN: / Vl. Unit. / valor).
	doc.Find("#tabResult tr").Each(func(_ int, tr *goquery.Selection) {
		texto := tr.Text()
		nome := strings.TrimSpace(tr.Find(".txtTit").First().Text())
		if nome == "" {
			return
		}
		it := ItemExtraido{Nome: nome, Unidade: "un", Quantidade: 1}
		if m := reEAN.FindStringSubmatch(texto); m != nil {
			it.EAN = m[1]
		}
		if m := regexp.MustCompile(`(?i)qtde?\.?:\s*([\d.,]+)`).FindStringSubmatch(texto); m != nil {
			it.Quantidade = numeroBR(m[1])
		}
		// A unidade vem no próprio span: no texto concatenado ela grudaria no span seguinte.
		tr.Find("span").Each(func(_ int, sp *goquery.Selection) {
			if m := regexp.MustCompile(`(?i)^UN:\s*([A-Za-z]+)$`).FindStringSubmatch(strings.TrimSpace(sp.Text())); m != nil {
				it.Unidade = strings.ToLower(m[1])
			}
		})
		if m := regexp.MustCompile(`(?i)vl\.?\s*unit\.?:\s*([\d.,]+)`).FindStringSubmatch(texto); m != nil {
			it.PrecoUnitarioCentavos = centavosBR(m[1])
		}
		if v := strings.TrimSpace(tr.Find(".valor").First().Text()); v != "" {
			it.TotalCentavos = centavosBR(v)
		}
		r.Itens = append(r.Itens, it)
	})

	// Layout 3 (MG real, validado por screenshot de 2026-12-14): linhas sem cabeçalho,
	// células "nome (Código: N)" | "Qtde total de ítens: X" | "UN: YY" | "Valor total R$: R$ Z".
	// Quantidade usa PONTO decimal com 3 casas (1.000 = 1; 2.035 = 2,035 kg).
	if len(r.Itens) == 0 {
		doc.Find("tr,div,li").FilterFunction(func(_ int, s *goquery.Selection) bool {
			if !strings.Contains(s.Text(), "Qtde total de ítens:") && !strings.Contains(s.Text(), "Qtde total de itens:") {
				return false
			}
			// só o contêiner mais interno da linha (sem outra linha dentro)
			return s.Find("tr,div,li").FilterFunction(func(_ int, t *goquery.Selection) bool {
				return strings.Contains(t.Text(), "Qtde total de ítens:") || strings.Contains(t.Text(), "Qtde total de itens:")
			}).Length() == 0
		}).Each(func(_ int, linha *goquery.Selection) {
			it := ItemExtraido{Unidade: "un", Quantidade: 1}
			celulas := linha.Children()
			if celulas.Length() == 0 {
				celulas = linha.Find("td,span,div")
			}
			celulas.Each(func(i int, c *goquery.Selection) {
				t := strings.TrimSpace(c.Text())
				switch {
				case regexp.MustCompile(`(?i)^Qtde total de [íi]tens:\s*([\d.,]+)$`).MatchString(t):
					m := regexp.MustCompile(`(?i)^Qtde total de [íi]tens:\s*([\d.,]+)$`).FindStringSubmatch(t)
					it.Quantidade = numeroQtdPortal(m[1])
				case regexp.MustCompile(`(?i)^UN:\s*([A-Za-z]+)$`).MatchString(t):
					m := regexp.MustCompile(`(?i)^UN:\s*([A-Za-z]+)$`).FindStringSubmatch(t)
					it.Unidade = strings.ToLower(m[1])
				case regexp.MustCompile(`(?i)^Valor total R\$:\s*R\$\s*([\d.,]+)$`).MatchString(t):
					m := regexp.MustCompile(`(?i)^Valor total R\$:\s*R\$\s*([\d.,]+)$`).FindStringSubmatch(t)
					it.TotalCentavos = centavosBR(m[1])
				case i == 0 && t != "":
					it.Nome = strings.TrimSpace(strings.Split(t, "(Código:")[0])
					// Código interno do portal (7 díg.) não é EAN; só 8–14 díg. contam.
					if m := reEAN.FindStringSubmatch(t); m != nil {
						it.EAN = m[1]
					}
				}
			})
			if it.Nome != "" {
				r.Itens = append(r.Itens, it)
			}
		})
	}

	// Layout 2: tabela com cabeçalho (Descrição/Produto, Qtd, Un, Vl Unit, Total).
	if len(r.Itens) == 0 {
		doc.Find("table").Each(func(_ int, tab *goquery.Selection) {
			if len(r.Itens) > 0 {
				return
			}
			cols := map[int]string{}
			tab.Find("tr").First().Find("th, td").Each(func(i int, c *goquery.Selection) {
				cols[i] = strings.ToLower(strings.TrimSpace(c.Text()))
			})
			idx := map[string]int{}
			for i, h := range cols {
				switch {
				case strings.Contains(h, "descri") || strings.Contains(h, "produto"):
					idx["nome"] = i
				case strings.Contains(h, "qtd") || strings.Contains(h, "quant"):
					idx["qtd"] = i
				case strings.Contains(h, "ean") || strings.Contains(h, "código") || strings.Contains(h, "codigo"):
					idx["ean"] = i
				case strings.Contains(h, "unit"):
					idx["unit"] = i
				case strings.Contains(h, "un"):
					idx["un"] = i
				case strings.Contains(h, "total") || strings.Contains(h, "valor"):
					idx["total"] = i
				}
			}
			if _, ok := idx["nome"]; !ok {
				return
			}
			linhas := tab.Find("tr")
			linhas.Slice(1, linhas.Length()).Each(func(_ int, tr *goquery.Selection) {
				celulas := tr.Find("td")
				if celulas.Length() == 0 {
					return
				}
				txt := func(chave string) string {
					if i, ok := idx[chave]; ok && i < celulas.Length() {
						return strings.TrimSpace(celulas.Eq(i).Text())
					}
					return ""
				}
				nome := txt("nome")
				if nome == "" {
					return
				}
				it := ItemExtraido{Nome: nome, Unidade: "un", Quantidade: 1}
				if v := reNaoDigito.ReplaceAllString(txt("ean"), ""); len(v) >= 8 && len(v) <= 14 {
					it.EAN = v
				}
				if v := txt("qtd"); v != "" {
					it.Quantidade = numeroBR(v)
				}
				if v := txt("un"); v != "" {
					it.Unidade = strings.ToLower(v)
				}
				if v := txt("unit"); v != "" {
					it.PrecoUnitarioCentavos = centavosBR(v)
				}
				if v := txt("total"); v != "" {
					it.TotalCentavos = centavosBR(v)
				}
				r.Itens = append(r.Itens, it)
			})
		})
	}

	if len(r.Itens) == 0 {
		return Resultado{}, fmt.Errorf("a página da SEFAZ não trouxe tabela de itens reconhecível")
	}
	return sanitizar(r), nil
}

func pareceDesafio(html string) bool {
	for _, marca := range []string{"challenges.cloudflare.com", "cf-turnstile-response", "Just a moment", "g-recaptcha", "hcaptcha"} {
		if strings.Contains(html, marca) {
			return true
		}
	}
	return false
}

// numeroBR lê "1.234,56" ou "1234.56" como float.
func numeroBR(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, "R$", ""))
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	}
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func centavosBR(s string) int64 {
	return int64(numeroBR(s)*100 + 0.5)
}

// numeroQtdPortal lê quantidades do portal: ponto com até 3 casas é decimal (1.000 = 1;
// 2.035 = 2,035), diferente dos preços em formato BR (1.234,56).
func numeroQtdPortal(s string) float64 {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, ",") && regexp.MustCompile(`^\d+\.\d{1,3}$`).MatchString(s) {
		v, _ := strconv.ParseFloat(s, 64)
		return v
	}
	return numeroBR(s)
}

func dataBRparaISO(data, hora string) string {
	p := strings.Split(data, "/")
	if len(p) != 3 {
		return ""
	}
	if hora == "" {
		hora = "00:00"
	}
	return p[2] + "-" + p[1] + "-" + p[0] + "T" + hora
}