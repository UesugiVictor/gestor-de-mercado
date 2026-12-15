// principal.js — dashboard: cards do mês, barras por categoria, últimas compras.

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
  document.getElementById('dash-cards').innerHTML = `
    <div class="card"><div class="card-rotulo">Total no mês</div><div class="card-valor">${fmtBRL(r.total_centavos)}</div></div>
    <div class="card"><div class="card-rotulo">Compras confirmadas</div><div class="card-valor">${r.num_compras}</div></div>
    <div class="card"><div class="card-rotulo">Ticket médio</div><div class="card-valor">${fmtBRL(r.ticket_medio_centavos)}</div></div>`;

  const barras = document.getElementById('dash-barras');
  const cats = r.por_categoria || [];
  if (!cats.length) {
    barras.innerHTML = '<div class="vazio">Nenhuma compra confirmada neste mês ainda.</div>';
  } else {
    const max = Math.max(1, ...cats.map(c => c.centavos)); // tudo zero não vira NaN%
    barras.innerHTML = cats.map(c => `
      <div class="barra-linha">
        <div class="barra-nome"><span class="ponto-cor" style="background:${esc(c.cor)}"></span>${esc(c.nome)}</div>
        <div class="barra-trilho"><div class="barra-preenchimento" style="width:${(c.centavos / max * 100).toFixed(1)}%;background:${esc(c.cor)}"></div></div>
        <div class="barra-valor">${fmtBRL(c.centavos)}</div>
      </div>`).join('');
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
}

document.addEventListener('DOMContentLoaded', () => {
  document.getElementById('dash-mes').addEventListener('change', e => {
    estado.mesAtual = e.target.value;
    carregarDashboard();
  });
});