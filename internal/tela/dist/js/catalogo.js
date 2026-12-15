// catalogo.js — produtos, categorias, mercados e histórico de preços.

let produtoEditando = null;
let mercadoEditando = null;
let categoriaEditando = null;

// ---- Produtos ----
async function carregarProdutos() {
  const busca = document.getElementById('produtos-busca').value;
  // A busca filtra só a tabela: estado.produtos é o cache completo dos selects do editor.
  const lista = await chamar('ListarProdutos', busca);
  renderCategorias();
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
    unidade: document.getElementById('mp-unidade').value,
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
  const el = document.getElementById('tabela-mercados');
  el.innerHTML = estado.mercados.length ? `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Nome</th><th>Apelido</th><th>CNPJ</th><th></th></tr></thead>
    <tbody>${estado.mercados.map(m => `
      <tr><td>${esc(m.nome)}</td><td>${esc(m.apelido || '—')}</td><td class="muted">${esc(m.cnpj || '—')}</td>
      <td class="num"><button class="btn btn-mini" onclick='abrirModalMercado(${JSON.stringify(m).replace(/'/g, "&#39;")})'>Editar</button></td></tr>`).join('')}
    </tbody></table></div>` : '<div class="vazio">Nenhum mercado cadastrado ainda.</div>';

  const ranking = await chamar('RankingMercados');
  const r = document.getElementById('tabela-ranking');
  r.innerHTML = ranking && ranking.length ? `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Mercado</th><th class="num">Compras</th><th class="num">Total</th><th class="num">Ticket médio</th></tr></thead>
    <tbody>${ranking.map(x => `
      <tr><td>${esc(x.mercado_nome)}</td><td class="num">${x.num_compras}</td>
      <td class="num">${fmtBRL(x.total_centavos)}</td><td class="num">${fmtBRL(x.ticket_medio)}</td></tr>`).join('')}
    </tbody></table></div>` : '<div class="vazio">Confirme compras para ver as estatísticas.</div>';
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