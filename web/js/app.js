(function () {
  'use strict';
  const bp = (() => {
    const p = location.pathname;
    if (p.startsWith('/tcc-ipnet')) return '/tcc-ipnet';
    const i = p.indexOf('/web'); // développement
    return '';
  })();
  const api = (chemin, opt) => fetch(bp + chemin, opt).then(async r => {
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || r.statusText);
    return j;
  });
  const $ = id => document.getElementById(id);
  const esc = s => String(s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const tpl = (s, iocs) => String(s).replace(/\{\{([A-Z0-9_]+)\}\}/g, (_, k) => esc(iocs[k] || _));

  let cfg = null, equipe = null, term = null, ws = null, fit = null;

  function ticketHtml(c) {
    const t = c.contenu.ticket;
    return `<div class="tk-head"><span>${t.id}</span><span>${t.priorite}</span></div>
      <h3>${t.titre}</h3><p>${tpl(t.description, cfg.iocs)}</p>
      <p><strong>Mission :</strong> ${t.mission}</p>`;
  }

  function pointsDe(e) {
    let s = 0;
    Object.values(e.etapes || {}).forEach(st => s += st.points || 0);
    s += e.resilience || 0;
    return s;
  }

  function fmt(ms) {
    const s = Math.max(0, Math.floor(ms/1000)), m = Math.floor(s/60), r = s%60;
    return String(m).padStart(2,'0')+':'+String(r).padStart(2,'0');
  }

  function majHud() {
    if (!equipe) return;
    $('hud-team').textContent = equipe.nom;
    $('hud-score').textContent = pointsDe(equipe);
    $('hud-res').textContent = equipe.resilience || 0;
    const ecoule = Date.now() - equipe.debutLe;
    $('hud-timer').textContent = fmt(ecoule) + ' / ' + cfg.dureeMinutes + ':00';
  }

  function etapeReglee(id) {
    const st = equipe.etapes[id];
    return st && (st.statut === 'resolue' || st.statut === 'passee');
  }

  function toutesPrecedentesResolues(indexActe, indexEtape) {
    const actes = cfg.contenu.actes;
    for (let a = 0; a < actes.length; a++) {
      for (let s = 0; s < actes[a].etapes.length; s++) {
        if (a === indexActe && s === indexEtape) return true;
        if (!etapeReglee(actes[a].etapes[s].id)) return false;
      }
    }
    return true;
  }

  function afficherActes() {
    const box = $('acts');
    box.innerHTML = '';
    cfg.contenu.actes.forEach((acte, ai) => {
      const entete = document.createElement('div');
      entete.className = 'acte-head';
      entete.innerHTML = `<span class="badge">Acte ${acte.id}</span><h2>${acte.titre}</h2><span class="muted small">${acte.duree}</span>`;
      box.appendChild(entete);
      acte.etapes.forEach((etape, si) => {
        const st = equipe.etapes[etape.id] || { statut:'ouverte', indices:0, erreurs:0, points:0 };
        const accessible = toutesPrecedentesResolues(ai, si);
        const el = document.createElement('section');
        el.className = 'card step' + (st.statut==='resolue'?' solved':'') + (accessible && st.statut==='ouverte'?' current':'') + (!accessible?' locked':'');
        el.id = 'step-' + etape.id;
        let badge = st.statut==='resolue' ? `<span class="badge ok">+${st.points} pts</span>` : (!accessible ? `<span class="badge">🔒</span>` : `<span class="badge">${cfg.pointsParEtape} pts</span>`);
        let html = `<div class="card-head"><span class="num">${ai+1}.${si+1}</span><h2>${etape.titre}</h2>${badge}</div>`;
        if (accessible) {
          html += `<p>${tpl(etape.question, cfg.iocs)}</p>`;
          if (etape.auto) {
            html += `<p class="format muted">Validation automatique via le terminal ou les boutons de confinement / Kyverno.</p>`;
            if (st.statut === 'resolue') html += `<div class="explain"><strong>OK.</strong> ${tpl(etape.explication, cfg.iocs)}</div>`;
          } else if (st.statut !== 'resolue') {
            html += `<p class="format">Format : ${etape.format}</p>
              <form class="row grow answer-form" data-step="${etape.id}">
                <input name="a" type="text" placeholder="${etape.placeholder}" spellcheck="false" autocomplete="off">
                <button class="btn primary" type="submit">Valider</button>
              </form>
              <div class="feedback" id="fb-${etape.id}"></div>`;
            for (let h=0; h<st.indices; h++) html += `<div class="hint-box"><div class="hl">Indice ${h+1}</div>${tpl(etape.indices[h], cfg.iocs)}</div>`;
            if (st.indices < (etape.indices||[]).length)
              html += `<button class="btn hint small" type="button" data-hint="${etape.id}">💡 Indice (−${cfg.coutsIndices[st.indices]} pts)</button>`;
          } else {
            html += `<div class="explain"><strong>Débrief.</strong> ${tpl(etape.explication, cfg.iocs)}</div>`;
            if (etape.attaque) html += `<div class="tags">${etape.attaque.map(a=>`<span class="tag">${a[0]} · ${a[1]}</span>`).join('')}</div>`;
          }
        }
        el.innerHTML = html;
        box.appendChild(el);
      });
    });
    // fin du parcours ?
    const toutFini = cfg.contenu.actes.every(a => a.etapes.every(s => etapeReglee(s.id)));
    if (toutFini) afficherFin();
  }

  function afficherFin() {
    $('end-card').hidden = false;
    const lignes = (cfg.contenu.resumeAttaque||[]).map(r =>
      `<tr><td class="mono">${r[0]}</td><td>${r[1]}</td><td>${r[2]}</td><td>${r[3]}</td></tr>`).join('');
    $('end-attack').innerHTML = `<thead><tr><th>ID</th><th>Technique</th><th>Tactique</th><th>Incident</th></tr></thead><tbody>${lignes}</tbody>`;
    $('end-score').innerHTML = [
      [pointsDe(equipe),'Points totaux'],[equipe.resilience||0,'Résilience'],
      [Object.values(equipe.etapes).filter(s=>s.statut==='resolue').length,'Étapes']
    ].map(b=>`<div class="score-box"><div class="v">${b[0]}</div><div class="l">${b[1]}</div></div>`).join('');
  }

  async function rafraichirEquipe() {
    equipe = await api('/api/team?code=' + encodeURIComponent(equipe.code));
    majHud(); afficherActes();
  }

  function connecterTerminal() {
    const el = $('term');
    el.innerHTML = '';
    term = new Terminal({ cursorBlink:true, fontSize:14, theme:{ background:'#000', foreground:'#d6e2f0' } });
    fit = new FitAddon.FitAddon();
    term.loadAddon(fit);
    term.open(el); fit.fit();
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    ws = new WebSocket(`${proto}://${location.host}${bp}/api/ws?code=${encodeURIComponent(equipe.code)}`);
    let ligne = '';
    ws.onmessage = (ev) => {
      if (ev.data === '[[CLEAR]]') { term.clear(); return; }
      term.write(ev.data.replace(/\n/g, '\r\n'));
    };
    ws.onclose = () => term.writeln('\r\n[déconnecté — rechargez la page]');
    term.onData(donnees => {
      for (const ch of donnees) {
        if (ch === '\r') {
          term.write('\r\n');
          ws.send(ligne);
          ligne = '';
        } else if (ch === '\u007f') {
          if (ligne.length) { ligne = ligne.slice(0,-1); term.write('\b \b'); }
        } else if (ch === '\u0003') {
          ligne = ''; term.write('^C\r\n'); ws.send('');
        } else {
          ligne += ch; term.write(ch);
        }
      }
    });
    window.addEventListener('resize', () => fit && fit.fit());
    $('btn-term-clear').onclick = () => { term.clear(); ws.send('clear'); };
  }

  async function demarrer() {
    cfg = await api('/api/config');
    document.title = cfg.projet + ' — ' + cfg.titre;
    $('brand-title').textContent = cfg.titre;
    $('start-title').textContent = cfg.titre;
    $('ticket-start').innerHTML = ticketHtml(cfg);
    $('policy-editor').value = cfg.modelePolitique || '';
    brancherAideMemoire();

    const sauvegarde = localStorage.getItem('tcc-ipnet-team');
    if (sauvegarde) {
      try {
        const { code, nom } = JSON.parse(sauvegarde);
        equipe = await api('/api/join', { method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({ code, nom }) });
        entrer();
        return;
      } catch (_) { localStorage.removeItem('tcc-ipnet-team'); }
    }

    $('join-form').onsubmit = async (e) => {
      e.preventDefault();
      $('join-err').textContent = '';
      try {
        equipe = await api('/api/join', {
          method:'POST', headers:{'Content-Type':'application/json'},
          body: JSON.stringify({ code: $('team-code').value, nom: $('team-name').value })
        });
        localStorage.setItem('tcc-ipnet-team', JSON.stringify({ code: equipe.code, nom: equipe.nom }));
        entrer();
      } catch (err) {
        $('join-err').textContent = err.message;
      }
    };
  }

  function entrer() {
    $('screen-start').hidden = true;
    $('screen-main').hidden = false;
    $('topbar').hidden = false;
    $('ticket-main').innerHTML = ticketHtml(cfg);
    majHud(); afficherActes(); connecterTerminal();
    setInterval(() => { if (equipe && !equipe.finLe) majHud(); }, 1000);
  }

  document.addEventListener('submit', async (e) => {
    const f = e.target.closest('.answer-form');
    if (!f) return;
    e.preventDefault();
    const etape = f.dataset.step, reponse = f.elements.a.value;
    try {
      const res = await api('/api/answer', {
        method:'POST', headers:{'Content-Type':'application/json'},
        body: JSON.stringify({ code: equipe.code, etape, reponse })
      });
      equipe = res.equipe;
      if (!res.ok) {
        const fb = $('fb-'+etape);
        if (fb) { fb.className = 'feedback bad'; fb.textContent = 'Incorrect — réessayez.'; }
      }
      majHud(); afficherActes();
    } catch (err) { alert(err.message); }
  });

  document.addEventListener('click', async (e) => {
    const bh = e.target.closest('[data-hint]');
    if (bh) {
      if (!confirm('Révéler un indice ?')) return;
      equipe = await api('/api/hint', { method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({ code: equipe.code, etape: bh.dataset.hint }) });
      afficherActes(); majHud();
    }
    const cb = e.target.closest('[data-contain]');
    if (cb) {
      try {
        const res = await api('/api/contain', {
          method:'POST', headers:{'Content-Type':'application/json'},
          body: JSON.stringify({ code: equipe.code, action: cb.dataset.contain })
        });
        equipe = res.equipe;
        $('contain-fb').className = 'feedback ok';
        $('contain-fb').textContent = 'Action validée : ' + res.auto;
        majHud(); afficherActes();
      } catch (err) {
        $('contain-fb').className = 'feedback bad';
        $('contain-fb').textContent = err.message;
      }
    }
  });

  $('btn-policy').onclick = async () => {
    $('policy-fb').textContent = 'Évaluation…';
    try {
      const res = await api('/api/policy', {
        method:'POST', headers:{'Content-Type':'application/json'},
        body: JSON.stringify({ code: equipe.code, yaml: $('policy-editor').value })
      });
      equipe = res.equipe;
      $('policy-fb').className = 'feedback ok';
      $('policy-fb').textContent = 'Points de résilience : ' + res.resultat.points + ' / 200';
      $('policy-out').hidden = false;
      $('policy-out').textContent = res.resultat.sortie || JSON.stringify(res.resultat.bloques, null, 2);
      majHud(); afficherActes();
    } catch (err) {
      $('policy-fb').className = 'feedback bad';
      $('policy-fb').textContent = err.message;
    }
  };

  function brancherAideMemoire() {
    if (!$('btn-cheat') || !cfg.contenu.aideMemoire) return;
    $('cheat-table').innerHTML = cfg.contenu.aideMemoire.map(r =>
      '<tr><td><code>'+r[0].replace(/</g,'&lt;')+'</code></td><td>'+r[1]+'</td></tr>').join('');
    $('btn-cheat').onclick = () => $('cheat').showModal();
  }

  $('btn-reset').onclick = () => {
    localStorage.removeItem('tcc-ipnet-team');
    location.href = bp + '/';
  };

  demarrer().catch(err => { document.body.innerHTML = '<p style="color:#ff5c6c;padding:2rem">Erreur de configuration : '+esc(err.message)+'</p>'; });
})();
