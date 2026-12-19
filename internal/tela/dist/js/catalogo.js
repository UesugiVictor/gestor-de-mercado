// catalogo.js — itens genéricos (famílias), produtos, categorias, mercados e histórico de preços.

let produtoEditando = null;
let mercadoEditando = null;
let categoriaEditando = null;
let grupoEditando = null;
let abaProdutos = 'produtos';

// ---- Abas da página Produtos ----
function trocarAbaProdutos(aba) {
  abaProdutos = aba;
  document.getElementById('aba-grupos').style.display = aba === 'grupos' ? '' : 'none';
  document.getElementById('aba-produtos').style.display = aba === 'produtos' ? '' : 'none';
  document.getElementById('aba-btn-grupos').classList.toggle('active', aba === 'grupos');
  document.getElementById('aba-btn-produtos').classList.toggle('active', aba === 'produtos');
  document.getElementById('btn-novo-grupo').style.display = aba === 'grupos' ? '' : 'none';
  document.getElementById('btn-novo-produto').style.display = aba === 'produtos' ? '' : 'none';
  document.getElementById('produtos-busca').style.display = aba === 'produtos' ? '' : 'none';
}

// ---- Itens genéricos (famílias) ----
async function carregarGrupos() {
  estado.grupos = await chamar('ListarGrupos', '');
  const el = document.getElementById('tabela-grupos');
  if (!estado.grupos.length) {
    el.innerHTML = '<div class="vazio">Nenhum item genérico ainda. Eles nascem na confirmação de compras com sugestão da IA, ou pelo botão "+ Item genérico".</div>';
    return;
  }
  el.innerHTML = `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Nome</th><th>Categoria</th><th>Unidade base</th><th>Tipo</th><th class="num">Marcas/SKUs</th><th></th></tr></thead>
    <tbody>${estado.grupos.map(g => `
      <tr>
        <td>${esc(g.nome)}</td>
        <td><span class="ponto-cor" style="display:inline-block;background:${esc(g.cor || corCategoria(g.categoria_id))}"></span> ${esc(g.categoria_nome || '—')}</td>
        <td>${esc(g.unidade_base)}</td>
        <td><span class="badge ${g.essencial ? 'badge-confirmed' : 'badge-review'} clicavel"
              onclick="alternarEssencialGrupo(${g.id})" title="Clique para alternar essencial/extra">${g.essencial ? 'Essencial' : 'Extra'}</span></td>
        <td class="num">${g.num_produtos}</td>
        <td class="num">
          <button class="btn btn-mini" onclick="verPrecosGrupo(${g.id})" title="Histórico de preços da família (todas as marcas)">📈</button>
          <button class="btn btn-mini" onclick='abrirModalGrupo(${JSON.stringify(g).replace(/'/g, "&#39;")})'>Editar</button>
          <button class="btn btn-mini" onclick="abrirModalMesclar('grupo',${g.id})" title="Mesclar em...">⇄</button>
          <button class="btn btn-mini btn-danger" onclick="excluirGrupo(${g.id})">✕</button>
        </td>
      </tr>`).join('')}
    </tbody></table></div>`;
}

function abrirModalGrupo(g) {
  grupoEditando = g || null;
  document.getElementById('modal-grupo-titulo').textContent = g ? 'Editar item genérico' : 'Novo item genérico';
  document.getElementById('mg-nome').value = g ? g.nome : '';
  document.getElementById('mg-categoria').innerHTML = opcoesCategorias(g ? g.categoria_id : 0);
  document.getElementById('mg-unidade').value = g ? g.unidade_base : 'un';
  document.getElementById('mg-essencial').checked = g ? !!g.essencial : true;
  abrirModal('modal-grupo');
}

async function salvarGrupo() {
  const nome = document.getElementById('mg-nome').value.trim();
  if (!nome) { toast('Dê um nome ao item genérico.', 'erro'); return; }
  try {
    await chamar('SalvarGrupo', {
      id: grupoEditando ? grupoEditando.id : 0,
      nome,
      categoria_id: parseInt(document.getElementById('mg-categoria').value, 10) || 0,
      unidade_base: document.getElementById('mg-unidade').value,
      essencial: document.getElementById('mg-essencial').checked,
    });
    fecharModal('modal-grupo');
    await carregarGrupos();
    toast('Item genérico salvo.');
  } catch (e) {
    toast(String(e), 'erro', 7000);
  }
}

async function alternarEssencialGrupo(id) {
  const g = estado.grupos.find(x => x.id === id);
  if (!g) return;
  try {
    await chamar('SalvarGrupo', {
      id: g.id, nome: g.nome, categoria_id: g.categoria_id,
      unidade_base: g.unidade_base, essencial: !g.essencial,
    });
    await carregarGrupos();
  } catch (e) {
    toast(String(e), 'erro', 7000);
  }
}

async function excluirGrupo(id) {
  if (!await confirmar('Excluir este item genérico? Só é possível sem marcas/SKUs vinculados.')) return;
  try {
    await chamar('ExcluirGrupo', id);
    await carregarGrupos();
    toast('Item genérico excluído.');
  } catch (e) {
    toast(String(e), 'erro', 7000);
  }
}

async function verPrecosGrupo(id) {
  const g = estado.grupos.find(x => x.id === id);
  const comp = await chamar('ComparativoPorGrupo', id, 0);
  document.getElementById('modal-precos-titulo').textContent =
    'Comparativo — ' + (g ? g.nome : comp.grupo_nome) + ' (por ' + comp.unidade_base + ')';
  const corpo = document.getElementById('modal-precos-corpo');
  if (!comp.historico || !comp.historico.length) {
    corpo.innerHTML = '<div class="vazio">Sem compras confirmadas com produtos desta família ainda.</div>';
  } else {
    // Em cima: resumo por mercado (menor / médio / último). Embaixo: linha do tempo.
    const resumo = comp.por_mercado && comp.por_mercado.length ? `
      <h2 style="margin-top:0">Por mercado</h2>
      <div class="tabela-wrap"><table class="tabela">
        <thead><tr><th>Mercado</th><th class="num">Menor</th><th class="num">Médio</th><th class="num">Último</th><th>Quando</th><th class="num">Compras</th></tr></thead>
        <tbody>${comp.por_mercado.map(m => `
          <tr><td>${esc(m.mercado_nome)}</td>
          <td class="num">${fmtBRL(Math.round(m.menor_base_centavos))}</td>
          <td class="num">${fmtBRL(Math.round(m.media_base_centavos))}</td>
          <td class="num">${fmtBRL(Math.round(m.ultimo_base_centavos))}</td>
          <td class="muted">${fmtData(m.ultima_data)}</td>
          <td class="num">${m.num_compras}</td></tr>`).join('')}
        </tbody></table></div>` : '';
    corpo.innerHTML = resumo + `
      <h2 style="margin-top:16px">Histórico (todas as marcas)</h2>
      <div class="tabela-wrap"><table class="tabela">
        <thead><tr><th>Data</th><th>Mercado</th><th>Marca/SKU</th><th class="num">Preço</th><th>Por</th></tr></thead>
        <tbody>${comp.historico.map(pt => `
          <tr><td>${fmtData(pt.data)}</td><td>${esc(pt.mercado_nome || '—')}</td>
          <td>${esc(pt.produto_nome)}</td>
          <td class="num">${fmtBRL(Math.round(pt.preco_base_centavos))}</td>
          <td class="muted">1 ${esc(pt.unidade_base)}</td></tr>`).join('')}
        </tbody></table></div>`;
  }
  abrirModal('modal-precos');
}

// ---- Produtos ----
async function carregarProdutos() {
  const busca = document.getElementById('produtos-busca').value;
  // A busca filtra só a tabela: estado.produtos é o cache completo dos selects do editor.
  const lista = await chamar('ListarProdutos', busca);
  renderCategorias();
  await carregarGrupos();
  const el = document.getElementById('tabela-produtos');
  if (!lista.length) {
    el.innerHTML = '<div class="vazio">Nenhum produto ainda. Eles nascem quando você liga um item da nota a um produto na revisão.</div>';
    return;
  }
  el.innerHTML = `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Produto</th><th>Categoria</th><th>Un</th><th>EAN</th><th class="num">Aliases</th><th></th></tr></thead>
    <tbody>${lista.map(p => `
      <tr>
        <td>${esc(p.nome)}</td>
        <td><span class="ponto-cor" style="display:inline-block;background:${esc(corCategoria(p.categoria_id))}"></span> ${esc(p.categoria_nome || '—')}</td>
        <td>${esc(p.unidade)}</td>
        <td class="muted">${esc(p.ean || '—')}</td>
        <td class="num">${(p.aliases || []).length}</td>
        <td class="num">
          <button class="btn btn-mini" onclick="verPrecos(${p.id})" title="Histórico de preços">📈</button>
          <button class="btn btn-mini" onclick='abrirModalProduto(${JSON.stringify(p).replace(/'/g, "&#39;")})'>Editar</button>
          <button class="btn btn-mini" onclick="abrirModalMesclar('produto',${p.id})" title="Mesclar em...">⇄</button>
          <button class="btn btn-mini btn-danger" onclick="excluirProduto(${p.id})">✕</button>
        </td>
      </tr>`).join('')}
    </tbody></table></div>`;
}

// Recarrega o cache completo (selects do editor) e a tabela filtrada (busca).
async function recarregarCatalogoProdutos() {
  estado.produtos = await chamar('ListarProdutos', '');
  await carregarProdutos();
}

function renderCategorias() {
  document.getElementById('lista-categorias').innerHTML = estado.categorias.map(c => `
    <span class="chip" onclick='abrirModalCategoria(${JSON.stringify(c).replace(/'/g, "&#39;")})'>
      <span class="ponto-cor" style="background:${esc(c.cor)}"></span>${esc(c.nome)}
      <span onclick="event.stopPropagation(); excluirCategoria(${c.id})" title="Excluir" style="color:var(--text-muted)">✕</span>
    </span>`).join('');
}

function abrirModalProduto(p, nomeSugerido) {
  produtoEditando = p || null;
  document.getElementById('modal-produto-titulo').textContent = p ? 'Editar produto' : 'Novo produto';
  document.getElementById('mp-nome').value = p ? p.nome : (nomeSugerido || '');
  document.getElementById('mp-categoria').innerHTML = opcoesCategorias(p ? p.categoria_id : 0);
  // Produto com unidade fora das opções (g, ml, pt…) ganha a opção: senão o select fica
  // vazio e salvar trocaria a unidade em silêncio por "un".
  const selUn = document.getElementById('mp-unidade');
  selUn.querySelectorAll('option[data-extra]').forEach(o => o.remove());
  const un = p && p.unidade ? p.unidade : 'un';
  if (![...selUn.options].some(o => o.value === un)) {
    const o = document.createElement('option');
    o.textContent = un;
    o.dataset.extra = '1';
    selUn.appendChild(o);
  }
  selUn.value = un;
  document.getElementById('mp-grupo').innerHTML = '<option value="0">— sem item genérico —</option>' +
    estado.grupos.map(g => `<option value="${g.id}" ${p && p.grupo_id === g.id ? 'selected' : ''}>${esc(g.nome)}</option>`).join('');
  document.getElementById('mp-pack-size').value = p && p.pack_size > 0 ? String(p.pack_size) : '';
  document.getElementById('mp-pack-unit').value = p ? (p.pack_unit || '') : '';
  document.getElementById('mp-ean').value = p ? (p.ean || '') : '';
  document.getElementById('mp-aliases').value = p ? (p.aliases || []).join('\n') : '';
  abrirModal('modal-produto');
}

async function salvarProduto() {
  const nome = document.getElementById('mp-nome').value.trim();
  if (!nome) { toast('Dê um nome ao produto.', 'erro'); return; }
  const p = {
    id: produtoEditando ? produtoEditando.id : 0,
    nome,
    categoria_id: parseInt(document.getElementById('mp-categoria').value, 10) || 0,
    grupo_id: parseInt(document.getElementById('mp-grupo').value, 10) || 0,
    unidade: document.getElementById('mp-unidade').value,
    pack_size: numeroDecimal(document.getElementById('mp-pack-size').value),
    pack_unit: document.getElementById('mp-pack-unit').value,
    ean: document.getElementById('mp-ean').value.trim(),
    aliases: document.getElementById('mp-aliases').value.split('\n').map(s => s.trim()).filter(Boolean),
  };
  try {
    const id = await chamar('SalvarProduto', p);
    fecharModal('modal-produto');
    estado.produtos = await chamar('ListarProdutos', '');
    // Veio do editor de compra ("＋ criar produto…"): liga o item ao produto recém-criado.
    if (estado.linhaNovoProduto !== null && estado.compraEditando) {
      const idx = estado.linhaNovoProduto;
      estado.linhaNovoProduto = null;
      const it = estado.compraEditando.itens[idx];
      if (it) {
        it.produto_id = id;
        it.novo_produto_nome = '';
        it.sugestao_ia = false; // o usuário criou o produto: não é mais sugestão
        it.categoria_id = 0;
        const corpo = document.querySelector('#ed-itens tbody');
        corpo.innerHTML = '';
        estado.compraEditando.itens.forEach((item, i) => corpo.insertAdjacentHTML('beforeend', linhaItem(item, i)));
      }
    } else {
      await carregarProdutos();
    }
    toast('Produto salvo.');
  } catch (e) {
    toast(String(e), 'erro');
  }
}

async function excluirProduto(id) {
  if (!await confirmar('Excluir este produto e seus aliases?')) return;
  try {
    await chamar('ExcluirProduto', id);
    await recarregarCatalogoProdutos();
    toast('Produto excluído.');
  } catch (e) {
    toast(String(e), 'erro', 7000);
  }
}

async function verPrecos(id) {
  const p = estado.produtos.find(x => x.id === id);
  document.getElementById('modal-precos-titulo').textContent = 'Histórico de preços — ' + (p ? p.nome : '');
  const pontos = await chamar('HistoricoPrecos', id);
  const corpo = document.getElementById('modal-precos-corpo');
  if (!pontos || !pontos.length) {
    corpo.innerHTML = '<div class="vazio">Sem compras confirmadas com este produto ainda.</div>';
  } else {
    corpo.innerHTML = `<div class="tabela-wrap"><table class="tabela">
      <thead><tr><th>Data</th><th>Mercado</th><th class="num">Preço</th><th>Por</th></tr></thead>
      <tbody>${pontos.map(pt => `
        <tr><td>${fmtData(pt.data)}</td><td>${esc(pt.mercado_nome || '—')}</td>
        <td class="num">${fmtBRL(Math.round(pt.preco_base_centavos))}</td>
        <td class="muted">1 ${esc(pt.unidade_base)}</td></tr>`).join('')}
      </tbody></table></div>`;
  }
  abrirModal('modal-precos');
}

// ---- Categorias ----
function abrirModalCategoria(c) {
  categoriaEditando = c || null;
  document.getElementById('modal-categoria-titulo').textContent = c ? 'Editar categoria' : 'Nova categoria';
  document.getElementById('mc-nome').value = c ? c.nome : '';
  document.getElementById('mc-cor').value = c ? c.cor : '#3b82f6';
  abrirModal('modal-categoria');
}

async function salvarCategoria() {
  const nome = document.getElementById('mc-nome').value.trim();
  if (!nome) { toast('Dê um nome à categoria.', 'erro'); return; }
  try {
    await chamar('SalvarCategoria', {
      id: categoriaEditando ? categoriaEditando.id : 0,
      nome, cor: document.getElementById('mc-cor').value, icone: '',
    });
    fecharModal('modal-categoria');
    estado.categorias = await chamar('ListarCategorias');
    await recarregarCatalogoProdutos();
    toast('Categoria salva.');
  } catch (e) {
    toast(String(e), 'erro');
  }
}

async function excluirCategoria(id) {
  if (!await confirmar('Excluir esta categoria?')) return;
  try {
    await chamar('ExcluirCategoria', id);
    estado.categorias = await chamar('ListarCategorias');
    await recarregarCatalogoProdutos();
    toast('Categoria excluída.');
  } catch (e) {
    toast(String(e), 'erro', 7000);
  }
}

// ---- Mercados ----
async function carregarMercados() {
  estado.mercados = await chamar('ListarMercados');
  // Painel 4 — cadastro de mercados.
  const el = document.getElementById('tabela-mercados');
  el.innerHTML = estado.mercados.length ? `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Nome</th><th>Apelido</th><th>CNPJ</th><th></th></tr></thead>
    <tbody>${estado.mercados.map(m => `
      <tr><td>${esc(m.nome)}</td><td>${esc(m.apelido || '—')}</td><td class="muted">${esc(m.cnpj || '—')}</td>
      <td class="num">
        <button class="btn btn-mini" onclick='abrirModalMercado(${JSON.stringify(m).replace(/'/g, "&#39;")})'>Editar</button>
        <button class="btn btn-mini" onclick="abrirModalMesclar('mercado',${m.id})" title="Mesclar em...">⇄</button>
      </td></tr>`).join('')}
    </tbody></table></div>` : '<div class="vazio">Nenhum mercado cadastrado ainda.</div>';

  const dias = parseInt(document.getElementById('mercados-janela').value, 10) || 0;
  const [indice, porCategoria, ranking] = await Promise.all([
    chamar('IndiceCestaMercados', dias),
    chamar('MelhorMercadoPorCategoria', dias),
    chamar('RankingMercadosJanela', dias),
  ]);

  // Painel 1 — índice de cesta equivalente.
  const ti = document.getElementById('tabela-indice');
  ti.innerHTML = indice && indice.length ? `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Mercado</th><th>Diferença vs. média</th><th class="num">Itens em comum</th><th class="num">Observações</th></tr></thead>
    <tbody>${indice.map(x => `
      <tr><td>${esc(x.mercado_nome)}</td>
      <td>${badgeIndice(x.indice_pct)}</td>
      <td class="num">${x.itens_comparados}${x.amostra_baixa ? ' <span class="muted">(poucos itens)</span>' : ''}</td>
      <td class="num">${x.num_observacoes}</td></tr>`).join('')}
    </tbody></table></div>`
    : '<div class="vazio">Compre os mesmos itens genéricos em pelo menos 2 mercados nesta janela para ver o índice.</div>';

  // Painel 2 — melhor mercado por categoria (mais barato → mais caro).
  const tc = document.getElementById('tabela-categoria-mercados');
  tc.innerHTML = porCategoria && porCategoria.length ? `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Categoria</th><th>Mercados (mais barato → mais caro)</th></tr></thead>
    <tbody>${porCategoria.map(cat => `
      <tr><td><span class="ponto-cor" style="display:inline-block;background:${esc(cat.cor || '#94a3b8')}"></span> ${esc(cat.categoria_nome)}</td>
      <td>${cat.mercados.map((m, i) => `${i + 1}º ${esc(m.mercado_nome)} ${badgeIndice(m.indice_pct)} <span class="muted">(${m.itens_comparados} ${m.itens_comparados === 1 ? 'item' : 'itens'})</span>`).join(' · ')}</td></tr>`).join('')}
    </tbody></table></div>`
    : '<div class="vazio">Sem categorias com o mesmo item genérico comprado em 2+ mercados nesta janela.</div>';

  // Painel 3 — volume e descontos.
  const r = document.getElementById('tabela-ranking');
  r.innerHTML = ranking && ranking.length ? `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Mercado</th><th class="num">Compras</th><th class="num">Total pago</th><th class="num">Ticket médio</th><th class="num">Desconto médio</th></tr></thead>
    <tbody>${ranking.map(x => `
      <tr><td>${esc(x.mercado_nome)}</td><td class="num">${x.num_compras}</td>
      <td class="num">${fmtBRL(x.total_centavos)}</td><td class="num">${fmtBRL(x.ticket_medio)}</td>
      <td class="num">${fmtPct(x.desconto_medio_pct)}</td></tr>`).join('')}
    </tbody></table></div>` : '<div class="vazio">Confirme compras para ver as estatísticas.</div>';
}

function fmtPct(v) {
  return (v > 0 ? '+' : '') + Number(v || 0).toFixed(1).replace('.', ',') + '%';
}

function badgeIndice(pct) {
  if (pct < 0) return `<span class="badge badge-confirmed">${fmtPct(pct)}</span>`;
  if (pct > 0) return `<span class="badge badge-caro">${fmtPct(pct)}</span>`;
  return `<span class="muted">${fmtPct(pct)}</span>`;
}

function abrirModalMercado(m) {
  mercadoEditando = m || null;
  document.getElementById('modal-mercado-titulo').textContent = m ? 'Editar mercado' : 'Novo mercado';
  document.getElementById('mm-nome').value = m ? m.nome : '';
  document.getElementById('mm-apelido').value = m ? (m.apelido || '') : '';
  document.getElementById('mm-cnpj').value = m ? (m.cnpj || '') : '';
  abrirModal('modal-mercado');
}

function novoMercadoRapido() { abrirModalMercado(); }

// ---- Mesclar duplicatas (grupos, produtos e mercados) ----
let mesclando = null; // { tipo: 'grupo'|'produto'|'mercado', origemId, origemNome }

function listaDoTipoMesclar(tipo) {
  if (tipo === 'grupo') return estado.grupos;
  if (tipo === 'produto') return estado.produtos;
  return estado.mercados;
}

function abrirModalMesclar(tipo, origemId) {
  const lista = listaDoTipoMesclar(tipo);
  const origem = lista.find(x => x.id === origemId);
  if (!origem) { toast('Registro não encontrado — recarregue a página.', 'erro'); return; }
  const destinos = lista.filter(x => x.id !== origemId);
  if (!destinos.length) { toast('Não há outro registro para mesclar.', 'info'); return; }
  mesclando = { tipo, origemId, origemNome: origem.nome };
  document.getElementById('modal-mesclar-titulo').textContent =
    tipo === 'grupo' ? 'Mesclar item genérico' : (tipo === 'produto' ? 'Mesclar produto' : 'Mesclar mercado');
  document.getElementById('mesclar-destino').innerHTML = destinos.map(x =>
    `<option value="${x.id}">${esc(tipo === 'mercado' ? (x.apelido || x.nome) : x.nome)}</option>`).join('');
  atualizarAvisoMesclar();
  abrirModal('modal-mesclar');
}

function atualizarAvisoMesclar() {
  if (!mesclando) return;
  const sel = document.getElementById('mesclar-destino');
  const destinoNome = sel.options[sel.selectedIndex] ? sel.options[sel.selectedIndex].textContent : '';
  const o = mesclando.origemNome;
  document.getElementById('mesclar-aviso').textContent = mesclando.tipo === 'grupo'
    ? `Todas as marcas/SKUs de "${o}" serão movidas para "${destinoNome}", e "${o}" será excluído.`
    : mesclando.tipo === 'produto'
      ? `Todos os itens de compras e aliases de "${o}" serão movidos para "${destinoNome}", e "${o}" será excluído.`
      : `Todas as compras de "${o}" serão movidas para "${destinoNome}", e "${o}" será excluído.`;
}

async function confirmarMesclar() {
  if (!mesclando) return;
  const destinoId = parseInt(document.getElementById('mesclar-destino').value, 10) || 0;
  if (!destinoId) { toast('Escolha o registro que vai permanecer.', 'erro'); return; }
  try {
    if (mesclando.tipo === 'grupo') {
      await chamar('MesclarGrupos', mesclando.origemId, destinoId);
    } else if (mesclando.tipo === 'produto') {
      await chamar('MesclarProdutos', mesclando.origemId, destinoId);
    } else {
      await chamar('MesclarMercados', mesclando.origemId, destinoId);
    }
    fecharModal('modal-mesclar');
    mesclando = null;
    await recarregarBase();
    if (document.getElementById('page-produtos').classList.contains('active')) await carregarProdutos();
    if (document.getElementById('page-mercados').classList.contains('active')) await carregarMercados();
    toast('Mesclagem concluída.');
  } catch (e) {
    toast(String(e), 'erro', 8000);
  }
}

async function salvarMercado() {
  const nome = document.getElementById('mm-nome').value.trim();
  if (!nome) { toast('Dê um nome ao mercado.', 'erro'); return; }
  try {
    const id = await chamar('SalvarMercado', {
      id: mercadoEditando ? mercadoEditando.id : 0,
      nome, apelido: document.getElementById('mm-apelido').value.trim(),
      cnpj: document.getElementById('mm-cnpj').value.trim(),
    });
    fecharModal('modal-mercado');
    estado.mercados = await chamar('ListarMercados');
    // Se o editor de compra estiver aberto, atualiza o select mantendo a seleção.
    if (estado.compraEditando && document.getElementById('page-editor').classList.contains('active')) {
      const sel = document.getElementById('ed-mercado');
      const anterior = parseInt(sel.value, 10) || 0;
      sel.innerHTML = opcoesMercados(mercadoEditando ? anterior : id);
      if (!mercadoEditando) estado.compraEditando.mercado_id = id;
    } else {
      await carregarMercados();
    }
    toast('Mercado salvo.');
  } catch (e) {
    toast(String(e), 'erro');
  }
}