// principal.js — dashboard: cards do mês (meta/média 3m, essencial vs extra, frequência),
// barras por categoria com drill-down, evolução mensal em CSS puro e últimas compras.

async function carregarDashboard() {
  const meses = await chamar('Meses');
  const sel = document.getElementById('dash-mes');
  const atual = new Date();
  const mesCorrente = atual.getFullYear() + '-' + String(atual.getMonth() + 1).padStart(2, '0');
  const lista = meses.includes(mesCorrente) ? meses : [mesCorrente, ...meses];
  if (!estado.mesAtual || !lista.includes(estado.mesAtual)) estado.mesAtual = lista[0];
  sel.innerHTML = lista.map(m =>
    `<option value="${m}" ${m === estado.mesAtual ? 'selected' : ''}>${fmtMes(m)}</option>`).join('');
  estado.mesAtual = sel.value;

  const r = await chamar('ResumoDoMes', estado.mesAtual);
  const freq = await chamar('PadraoFrequencia', estado.mesAtual, 0);

  // Card 1: total no mês vs meta e vs média dos 3 meses anteriores.
  const sub1 = [];
  if (r.meta_mensal_centavos > 0) {
    const pct = r.total_centavos / r.meta_mensal_centavos * 100;
    sub1.push(`<span class="${pct > 100 ? 'estourou' : ''}">${pct.toFixed(0)}% da meta de ${fmtBRL(r.meta_mensal_centavos)}</span>`);
  }
  if (r.media_3m_centavos > 0) {
    const delta = (r.total_centavos - r.media_3m_centavos) / r.media_3m_centavos * 100;
    sub1.push(`${delta > 0 ? '+' : ''}${delta.toFixed(0)}% vs média 3m`);
  }
  // Card 2: essencial vs extra (sem_grupo é aviso discreto, não entra nos %).
  const q = r.essencial || {};
  const sub2 = [`${fmtBRL(q.extra_centavos || 0)} em extra`];
  if (q.sem_grupo_centavos > 0) sub2.push(`${fmtBRL(q.sem_grupo_centavos)} sem grupo`);
  // Card 3: compras + intervalo médio entre idas no mês.
  const sub3 = freq.intervalo_medio_dias > 0
    ? `a cada ${String(freq.intervalo_medio_dias).replace('.', ',')} dias` : '';
  // Card 4: ticket médio + descontos do mês.
  const sub4 = r.desconto_centavos > 0 ? `descontos: ${fmtBRL(r.desconto_centavos)}` : '';

  document.getElementById('dash-cards').innerHTML = `
    <div class="card"><div class="card-rotulo">Total no mês</div><div class="card-valor">${fmtBRL(r.total_centavos)}</div><div class="card-sub">${sub1.join(' · ')}</div></div>
    <div class="card"><div class="card-rotulo">Essencial vs. Extra</div><div class="card-valor">${(q.pct_essencial || 0).toFixed(0)}% essencial</div><div class="card-sub">${sub2.join(' · ')}</div></div>
    <div class="card"><div class="card-rotulo">Compras confirmadas</div><div class="card-valor">${r.num_compras}</div><div class="card-sub">${sub3}</div></div>
    <div class="card"><div class="card-rotulo">Ticket médio</div><div class="card-valor">${fmtBRL(r.ticket_medio_centavos)}</div><div class="card-sub">${sub4}</div></div>`;

  const barras = document.getElementById('dash-barras');
  const cats = r.por_categoria || [];
  if (!cats.length) {
    barras.innerHTML = '<div class="vazio">Nenhuma compra confirmada neste mês ainda.</div>';
  } else {
    const max = Math.max(1, ...cats.map(c => c.centavos)); // tudo zero não vira NaN%
    barras.innerHTML = cats.map(c => {
      // "Não detalhado" não é categoria real: sem drill-down.
      const clicavel = c.nome !== 'Não detalhado';
      let valor = fmtBRL(c.centavos);
      if (c.meta_centavos > 0) {
        const pct = Math.round(c.centavos / c.meta_centavos * 100);
        valor = `<span class="${c.centavos > c.meta_centavos ? 'estourou' : ''}">${fmtBRL(c.centavos)} / ${fmtBRL(c.meta_centavos)} (${pct}%)</span>`;
      }
      const onclick = clicavel
        ? ` onclick='abrirDrillDownCategoria(${c.categoria_id}, ${JSON.stringify(c.nome).replace(/'/g, "&#39;")})'` : '';
      return `
      <div class="barra-linha${clicavel ? ' clicavel' : ''}"${onclick}>
        <div class="barra-nome"><span class="ponto-cor" style="background:${esc(c.cor)}"></span>${esc(c.nome)}</div>
        <div class="barra-trilho"><div class="barra-preenchimento" style="width:${(c.centavos / max * 100).toFixed(1)}%;background:${esc(c.cor)}"></div></div>
        <div class="barra-valor">${valor}</div>
      </div>`;
    }).join('');
  }

  // Invariante do backend: Σ barras − descontos = total pago. As barras são valores de
  // item (bruto); "Não detalhado" cobre notas cujos itens somam menos que o pago.
  const descontoMes = document.getElementById('dash-desconto');
  const naoDetalhado = cats.find(c => c.nome === 'Não detalhado' && !c.categoria_id);
  const notas = [];
  if (r.desconto_centavos > 0) {
    notas.push(`Descontos no mês: ${fmtBRL(r.desconto_centavos)}. As barras somam os valores dos itens; descontadas, dão o total pago de ${fmtBRL(r.total_centavos)}.`);
  }
  if (naoDetalhado) {
    notas.push(`"Não detalhado" é a parte do valor pago em notas cujos itens somam menos que o total (itens faltando).`);
  }
  descontoMes.textContent = notas.join(' ');
  descontoMes.style.display = notas.length ? '' : 'none';

  const ultimas = r.ultimas || [];
  document.getElementById('dash-ultimas').innerHTML = ultimas.length ? `
    <div class="tabela-wrap"><table class="tabela">
      <thead><tr><th>Data</th><th>Mercado</th><th class="num">Total</th><th class="num">Itens</th></tr></thead>
      <tbody>${ultimas.map(u => `
        <tr class="clicavel" onclick="abrirCompra(${u.id})">
          <td>${fmtData(u.data)}</td><td>${esc(u.mercado_nome || '—')}</td>
          <td class="num">${fmtBRL(u.total_centavos)}</td><td class="num">${u.num_itens}</td>
        </tr>`).join('')}
      </tbody>
    </table></div>` : '<div class="vazio">Sem compras neste mês.</div>';

  await carregarEvolucao();
}

// Evolução mensal: colunas verticais em CSS puro (sem biblioteca), com linha tracejada
// na Meta Mensal (quando definida) ou na Média 3m.
async function carregarEvolucao() {
  const ev = await chamar('EvolucaoMensal', estado.mesAtual, 12);
  const el = document.getElementById('dash-evolucao');
  const pontos = ev.meses || [];
  if (!pontos.length) {
    el.innerHTML = '<div class="vazio">Sem compras confirmadas para mostrar a evolução.</div>';
    return;
  }
  const referencia = ev.meta_mensal_centavos > 0 ? ev.meta_mensal_centavos : ev.media_3m_centavos;
  const rotuloRef = ev.meta_mensal_centavos > 0 ? 'Meta mensal' : 'Média 3m';
  const max = Math.max(1, ...pontos.map(p => p.total_centavos), referencia);
  const colunas = pontos.map(p => {
    const h = (p.total_centavos / max * 100).toFixed(1);
    const titulo = `${fmtMes(p.mes)}: ${fmtBRL(p.total_centavos)} · ${p.num_compras} compra(s) · essencial ${fmtBRL(p.essencial_centavos)} · extra ${fmtBRL(p.extra_centavos)}`;
    return `<div class="evolucao-coluna" style="height:${h}%" title="${esc(titulo)}"></div>`;
  }).join('');
  const linha = referencia > 0
    ? `<div class="evolucao-meta" style="bottom:${(referencia / max * 100).toFixed(1)}%" title="${rotuloRef}: ${fmtBRL(referencia)}"></div>` : '';
  el.innerHTML = `
    <div class="evolucao-area">${linha}${colunas}</div>
    <div class="evolucao-rotulos">${pontos.map(p => `<span>${fmtMes(p.mes)}</span>`).join('')}</div>
    ${referencia > 0 ? `<div class="muted" style="margin-top:6px">– – ${rotuloRef}: ${fmtBRL(referencia)}</div>` : ''}`;
}

// ---- Drill-down por categoria ----
async function abrirDrillDownCategoria(categoriaID, nome) {
  const d = await chamar('DetalheCategoriaNoMes', estado.mesAtual, categoriaID);
  document.getElementById('drilldown-titulo').textContent =
    `${nome} — ${fmtMes(d.mes)} · ${fmtBRL(d.total_centavos)}`;
  const itens = d.por_item || [];
  const lanc = d.lancamentos || [];
  const tipo = it => it.essencial === null || it.essencial === undefined
    ? '<span class="muted">—</span>'
    : `<span class="badge ${it.essencial ? 'badge-confirmed' : 'badge-review'}">${it.essencial ? 'Essencial' : 'Extra'}</span>`;
  document.getElementById('drilldown-corpo').innerHTML = `
    <h2 style="margin-top:0">Itens da categoria</h2>
    ${itens.length ? `<div class="tabela-wrap"><table class="tabela">
      <thead><tr><th>Item</th><th>Tipo</th><th class="num">Ocorrências</th><th class="num">Total</th><th class="num">% da categoria</th></tr></thead>
      <tbody>${itens.map(it => `
        <tr${it.grupo_id > 0 ? ` class="clicavel" onclick="fecharModal('modal-drilldown'); verPrecosGrupo(${it.grupo_id})" title="Abrir comparativo da família"` : ''}>
          <td>${esc(it.nome)}</td><td>${tipo(it)}</td>
          <td class="num">${it.num_ocorrencias}</td><td class="num">${fmtBRL(it.total_centavos)}</td>
          <td class="num">${fmtPct(it.pct_categoria)}</td></tr>`).join('')}
      </tbody></table></div>` : '<div class="vazio">Sem itens nesta categoria no mês.</div>'}
    <h2 style="margin-top:16px">Lançamentos (clique para abrir a compra)</h2>
    ${lanc.length ? `<div class="tabela-wrap"><table class="tabela">
      <thead><tr><th>Data</th><th>Mercado</th><th>Nome na nota</th><th class="num">Qtd</th><th>Un</th><th class="num">Total</th></tr></thead>
      <tbody>${lanc.map(l => `
        <tr class="clicavel" onclick="fecharModal('modal-drilldown'); abrirCompra(${l.compra_id})">
          <td>${fmtData(l.data)}</td><td>${esc(l.mercado_nome || '—')}</td><td>${esc(l.nome_bruto)}</td>
          <td class="num">${String(l.quantidade).replace('.', ',')}</td><td>${esc(l.unidade)}</td>
          <td class="num">${fmtBRL(l.total_centavos)}</td></tr>`).join('')}
      </tbody></table></div>` : '<div class="vazio">Sem lançamentos.</div>'}`;
  abrirModal('modal-drilldown');
}

// ---- Metas ----
async function abrirModalMetas() {
  const m = await chamar('ObterMetas');
  document.getElementById('meta-mensal').value = m.mensal_centavos > 0 ? centavosParaInput(m.mensal_centavos) : '';
  document.getElementById('metas-categorias').innerHTML = estado.categorias.map(c => `
    <label style="display:flex;align-items:center;gap:10px;margin-bottom:8px">
      <span style="flex:1"><span class="ponto-cor" style="display:inline-block;background:${esc(c.cor)}"></span> ${esc(c.nome)}</span>
      <input class="input" style="max-width:130px" inputmode="decimal" data-cat="${c.id}" placeholder="0,00"
        value="${m.por_categoria && m.por_categoria[c.id] ? centavosParaInput(m.por_categoria[c.id]) : ''}" />
    </label>`).join('');
  abrirModal('modal-metas');
}

async function salvarMetas() {
  const porCategoria = {};
  document.querySelectorAll('#metas-categorias input[data-cat]').forEach(inp => {
    const v = reaisParaCentavos(inp.value);
    if (v > 0) porCategoria[inp.dataset.cat] = v;
  });
  try {
    await chamar('SalvarMetas', {
      mensal_centavos: reaisParaCentavos(document.getElementById('meta-mensal').value),
      por_categoria: porCategoria,
    });
    fecharModal('modal-metas');
    toast('Metas salvas.');
    await carregarDashboard();
  } catch (e) {
    toast(String(e), 'erro', 8000);
  }
}

document.addEventListener('DOMContentLoaded', () => {
  document.getElementById('dash-mes').addEventListener('change', e => {
    estado.mesAtual = e.target.value;
    carregarDashboard();
  });
});