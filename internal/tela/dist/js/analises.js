// analises.js — Pareto de itens, inflação pessoal e formato das compras (Fase 4).
// Janela única no topo; os três painéis leem os mesmos dias.

async function carregarAnalises() {
  const dias = parseInt(document.getElementById('analises-janela').value, 10) || 0;
  const [pareto, inflacao, freq] = await Promise.all([
    chamar('ParetoItens', dias, 20),
    chamar('InflacaoPessoal', dias),
    chamar('PadraoFrequencia', '', dias),
  ]);
  renderPareto(pareto || []);
  renderInflacao(inflacao, dias);
  renderFrequencia(freq);
}

function renderPareto(lista) {
  const el = document.getElementById('tabela-pareto');
  if (!lista.length) {
    el.innerHTML = '<div class="vazio">Sem compras confirmadas nesta janela.</div>';
    return;
  }
  el.innerHTML = `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Item</th><th>Categoria</th><th>Tipo</th><th class="num">Compras</th><th class="num">Total</th><th class="num">% do gasto</th><th style="min-width:140px">% acumulado</th></tr></thead>
    <tbody>${lista.map(it => {
      const tipo = it.essencial === null || it.essencial === undefined
        ? '<span class="muted">—</span>'
        : `<span class="badge ${it.essencial ? 'badge-confirmed' : 'badge-review'}">${it.essencial ? 'Essencial' : 'Extra'}</span>`;
      const clique = it.grupo_id > 0
        ? ` class="clicavel" onclick="verPrecosGrupo(${it.grupo_id})" title="Abrir comparativo de preços da família"` : '';
      return `
      <tr${clique}>
        <td>${esc(it.nome)}</td>
        <td><span class="ponto-cor" style="display:inline-block;background:${esc(it.cor || '#94a3b8')}"></span> ${esc(it.categoria_nome || '—')}</td>
        <td>${tipo}</td>
        <td class="num">${it.num_compras}</td>
        <td class="num">${fmtBRL(it.total_centavos)}</td>
        <td class="num">${fmtPct(it.pct_total)}</td>
        <td><div class="mini-barra"><div class="mini-barra-preenchimento" style="width:${Math.min(100, it.pct_acumulado)}%"></div></div>
            <span class="muted">${fmtPct(it.pct_acumulado)}</span></td>
      </tr>`;
    }).join('')}
    </tbody></table></div>`;
}

function renderInflacao(res, dias) {
  const resumo = document.getElementById('inflacao-resumo');
  const el = document.getElementById('tabela-inflacao');
  const itens = (res && res.itens) || [];
  const janela = dias > 0 ? `nos últimos ${dias} dias` : 'em todo o histórico';
  if (!itens.length) {
    resumo.textContent = '';
    el.innerHTML = '<div class="vazio">Sem itens genéricos recorrentes (2+ compras com pelo menos 14 dias de intervalo) nesta janela.</div>';
    return;
  }
  const pct = res.indice_pessoal_pct || 0;
  resumo.innerHTML = `Sua cesta variou <strong class="${pct > 0 ? 'estourou' : ''}">${fmtPct(pct)}</strong> ${janela}
    (média ponderada pelo gasto; só itens na mesma unidade-base do grupo).`;
  el.innerHTML = `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Item genérico</th><th>Por</th><th class="num">1º preço</th><th class="num">Último preço</th><th>Variação</th><th class="num">Compras</th><th class="num">Gasto na janela</th></tr></thead>
    <tbody>${itens.map(it => `
      <tr class="clicavel" onclick="verPrecosGrupo(${it.grupo_id})" title="Abrir comparativo de preços da família">
        <td>${esc(it.grupo_nome)}</td>
        <td class="muted">1 ${esc(it.unidade_base)}</td>
        <td class="num">${fmtBRL(Math.round(it.primeiro_preco_base))}<div class="muted">${fmtData(it.primeira_data)}</div></td>
        <td class="num">${fmtBRL(Math.round(it.ultimo_preco_base))}<div class="muted">${fmtData(it.ultima_data)}</div></td>
        <td>${it.variacao_pct > 0 ? `<span class="badge badge-caro">${fmtPct(it.variacao_pct)}</span>`
          : it.variacao_pct < 0 ? `<span class="badge badge-confirmed">${fmtPct(it.variacao_pct)}</span>`
          : `<span class="muted">${fmtPct(it.variacao_pct)}</span>`}</td>
        <td class="num">${it.num_compras}</td>
        <td class="num">${fmtBRL(it.gasto_janela_centavos)}</td>
      </tr>`).join('')}
    </tbody></table></div>`;
}

function renderFrequencia(p) {
  const resumo = document.getElementById('frequencia-resumo');
  const el = document.getElementById('tabela-frequencia');
  if (!p || !p.total_compras) {
    resumo.textContent = '';
    el.innerHTML = '<div class="vazio">Sem compras confirmadas nesta janela.</div>';
    return;
  }
  resumo.textContent = p.intervalo_medio_dias > 0
    ? `${p.total_compras} ida(s) ao mercado, a cada ${String(p.intervalo_medio_dias).replace('.', ',')} dias em média · total ${fmtBRL(p.total_centavos)}.`
    : `${p.total_compras} ida(s) ao mercado · total ${fmtBRL(p.total_centavos)}.`;
  const faixas = p.faixas || [];
  el.innerHTML = `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Faixa</th><th class="num">Idas</th><th class="num">Total</th><th class="num">% do gasto</th><th class="num">Ticket médio</th></tr></thead>
    <tbody>${faixas.map(f => `
      <tr><td>${esc(f.faixa)}</td>
      <td class="num">${f.num_compras}</td>
      <td class="num">${fmtBRL(f.total_centavos)}</td>
      <td><div class="mini-barra"><div class="mini-barra-preenchimento" style="width:${Math.min(100, f.pct_total)}%"></div></div>
          <span class="muted">${fmtPct(f.pct_total)}</span></td>
      <td class="num">${fmtBRL(f.ticket_medio)}</td></tr>`).join('')}
    </tbody></table></div>`;
}