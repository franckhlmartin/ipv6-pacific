/**
 * HE-visible IPv4/IPv6 peer graph among economies (home page).
 * Node homes prefer EEZ map path centers; fallback to [lon,lat] centroids.
 * Green edges = IPv6 only; red = IPv4 only; blue = dual.
 * Node fill green if economy has HE-listed ASN with IPv6 routes.
 */
(function () {
  'use strict';

  var data = window.__COUNTRY_PEER_GRAPH__;
  var root = document.getElementById('country-peer-graph');
  if (!root || !data || !Array.isArray(data.nodes)) {
    return;
  }

  var allNodes = data.nodes.slice();
  var allEdges = Array.isArray(data.edges) ? data.edges.slice() : [];
  var svgHost = root.querySelector('[data-peer-graph-svg]');
  var listHost = root.querySelector('[data-peer-graph-list]');
  var detailHost = root.querySelector('[data-peer-graph-detail]');
  var nameByISO = {};
  var roleByISO = {};
  allNodes.forEach(function (n) {
    nameByISO[n.iso2] = n.name || n.iso2;
    roleByISO[n.iso2] = n.role === 'transit' ? 'transit' : 'listed';
  });
  var includeTransit = false;
  try {
    includeTransit = sessionStorage.getItem('country-peer-graph-scope') === 'transit';
  } catch (e) {
    includeTransit = false;
  }

  function isTransit(iso) {
    return roleByISO[iso] === 'transit';
  }

  function visibleNodes() {
    if (includeTransit) {
      return allNodes.slice();
    }
    return allNodes.filter(function (n) {
      return n.role !== 'transit';
    });
  }

  function visibleEdges() {
    if (includeTransit) {
      return allEdges.slice();
    }
    return allEdges.filter(function (e) {
      return !isTransit(e.a) && !isTransit(e.b);
    });
  }

  var nodes = visibleNodes();
  var edges = visibleEdges();

  function edgeFlags(e) {
    var v4 = !!e.ipv4;
    var v6 = !!e.ipv6;
    if (!v4 && !v6) {
      v6 = true;
    }
    return { v4: v4, v6: v6 };
  }

  function edgeFamilyLabel(e) {
    var f = edgeFlags(e);
    if (f.v4 && f.v6) {
      return 'IPv4+IPv6';
    }
    return f.v6 ? 'IPv6' : 'IPv4';
  }

  function edgePairClass(e) {
    var f = edgeFlags(e);
    if (f.v4 && f.v6) {
      return 'peer-graph-pair--dual';
    }
    return f.v6 ? 'peer-graph-pair--v6' : 'peer-graph-pair--v4';
  }

  function economyLabel(iso) {
    return (nameByISO[iso] || iso) + ' (' + iso + ')';
  }

  /** Orient edge text so selectedISO (when set) appears on the left.
   * familySource: ASN pair (preferred) or economy edge — drives the (IPv4)/(IPv6)/(IPv4+IPv6) label. */
  function pairText(e, selectedISO, familySource) {
    var left = e.a;
    var right = e.b;
    if (selectedISO && e.b === selectedISO) {
      left = e.b;
      right = e.a;
    }
    return (
      economyLabel(left) +
      ' ↔ ' +
      economyLabel(right) +
      ' (' +
      edgeFamilyLabel(familySource || e) +
      ')'
    );
  }

  function asnLabel(num, name) {
    var base = 'AS' + num;
    if (name && String(name).trim()) {
      return base + ' ' + String(name).trim();
    }
    return base;
  }

  function formatAsnVia(p, selectedISO) {
    var leftNum = p.a;
    var leftName = p.a_name;
    var rightNum = p.b;
    var rightName = p.b_name;
    if (selectedISO && p.b_iso === selectedISO && p.a_iso !== selectedISO) {
      leftNum = p.b;
      leftName = p.b_name;
      rightNum = p.a;
      rightName = p.a_name;
    }
    return ' via ' + asnLabel(leftNum, leftName) + ' ↔ ' + asnLabel(rightNum, rightName);
  }

  function pairFamilyClass(p, edge) {
    if (p && (p.ipv4 || p.ipv6)) {
      return edgePairClass(p);
    }
    return edgePairClass(edge);
  }

  var listTitle = root.querySelector('.peer-graph-list-title');

  function renderPairList(iso) {
    if (!listHost) {
      return;
    }
    listHost.textContent = '';
    if (edges.length === 0) {
      listHost.textContent =
        'No HE-visible IPv4/IPv6 peers among HE country-listed ASNs across economies.';
      if (listTitle) {
        listTitle.textContent = 'Economy pairs (text)';
      }
      return;
    }
    if (!iso) {
      listHost.textContent = 'Select a country in the diagram to list its HE-visible peer pairs.';
      if (listTitle) {
        listTitle.textContent = 'Economy pairs (text)';
      }
      return;
    }
    var filtered = edges.filter(function (e) {
      return e.a === iso || e.b === iso;
    });
    if (listTitle) {
      listTitle.textContent =
        'Peer pairs for ' + (nameByISO[iso] || iso) + ' (' + iso + ')';
    }
    if (filtered.length === 0) {
      listHost.textContent = isTransit(iso)
        ? 'No HE-visible peers with monitored economies for ' +
          (nameByISO[iso] || iso) +
          ' (' +
          iso +
          ').'
        : includeTransit
          ? 'No HE-visible peers among listed economies or transit countries for ' +
            (nameByISO[iso] || iso) +
            ' (' +
            iso +
            ').'
          : 'No HE-visible peers among other monitored economies for ' +
            (nameByISO[iso] || iso) +
            ' (' +
            iso +
            ').';
      return;
    }
    var ul = document.createElement('ul');
    ul.className = 'peer-graph-pairs';
    filtered.forEach(function (e) {
      var pairs = e.pairs && e.pairs.length ? e.pairs : [null];
      pairs.forEach(function (p) {
        var li = document.createElement('li');
        var familySrc = p && (p.ipv4 || p.ipv6) ? p : e;
        li.className = pairFamilyClass(p, e);
        li.textContent = pairText(e, iso, familySrc) + (p ? formatAsnVia(p, iso) : '');
        ul.appendChild(li);
      });
      if (e.pairs_truncated) {
        var more = document.createElement('li');
        more.textContent =
          '… additional ASN pairs for ' + economyLabel(e.a === iso ? e.b : e.a) + ' truncated in index.';
        ul.appendChild(more);
      }
    });
    listHost.appendChild(ul);
  }

  renderPairList(null);

  function syncScopeButtons() {
    var group = root.querySelector('.peer-graph-scope');
    if (!group) {
      return;
    }
    var buttons = group.querySelectorAll('[data-peer-scope]');
    for (var i = 0; i < buttons.length; i++) {
      var on = buttons[i].getAttribute('data-peer-scope') === (includeTransit ? 'transit' : 'listed');
      buttons[i].setAttribute('aria-checked', on ? 'true' : 'false');
    }
  }

  function setScope(nextTransit) {
    includeTransit = !!nextTransit;
    try {
      sessionStorage.setItem('country-peer-graph-scope', includeTransit ? 'transit' : 'listed');
    } catch (e) {
      /* ignore */
    }
    nodes = visibleNodes();
    edges = visibleEdges();
    syncScopeButtons();
    renderPairList(null);
    if (svgHost) {
      svgHost.textContent = '';
      svgHost.hidden = nodes.length < 2;
    }
    if (svgHost && nodes.length >= 2) {
      renderGraph(pickLayout());
    }
  }

  (function wireScope() {
    var group = root.querySelector('.peer-graph-scope');
    if (!group) {
      return;
    }
    var hasTransit = allNodes.some(function (n) {
      return n.role === 'transit';
    });
    if (!hasTransit) {
      group.hidden = true;
      includeTransit = false;
    }
    syncScopeButtons();
    group.addEventListener('click', function (ev) {
      var btn = ev.target.closest('[data-peer-scope]');
      if (!btn) {
        return;
      }
      setScope(btn.getAttribute('data-peer-scope') === 'transit');
    });
  })();

  if (!svgHost || nodes.length < 2) {
    if (svgHost) {
      svgHost.hidden = true;
    }
    return;
  }

  /** Normalized 0–1 positions from EEZ path bbox centers (viewBox space). */
  function eezNormPositions() {
    var eezRoot = document.getElementById('eez-map-root');
    var svg = eezRoot && eezRoot.querySelector('svg.eez-map-svg, svg');
    if (!svg) {
      return null;
    }
    var vb = (svg.getAttribute('viewBox') || '0 0 385 215').trim().split(/[\s,]+/);
    if (vb.length < 4) {
      return null;
    }
    var vx = parseFloat(vb[0]) || 0;
    var vy = parseFloat(vb[1]) || 0;
    var vw = parseFloat(vb[2]) || 0;
    var vh = parseFloat(vb[3]) || 0;
    if (!(vw > 0) || !(vh > 0)) {
      return null;
    }
    var out = {};
    var paths = svg.querySelectorAll('path[data-iso2]');
    var found = 0;
    for (var i = 0; i < paths.length; i++) {
      var path = paths[i];
      var iso = path.getAttribute('data-iso2');
      if (!iso) {
        continue;
      }
      try {
        var box = path.getBBox();
        if (!(box.width > 0.2) || !(box.height > 0.2)) {
          continue;
        }
        var cx = box.x + box.width / 2;
        var cy = box.y + box.height / 2;
        out[iso] = {
          nx: (cx - vx) / vw,
          ny: (cy - vy) / vh
        };
        found++;
      } catch (e) {
        /* ignore */
      }
    }
    if (found < 2) {
      return null;
    }
    return { positions: out, aspect: vh / vw };
  }

  /** Normalized 0–1 from lon/lat centroids (equirectangular over node bbox). */
  function centroidNormPositions() {
    var pts = [];
    nodes.forEach(function (n) {
      if (n.centroid && n.centroid.length === 2) {
        pts.push({ iso: n.iso2, lon: n.centroid[0], lat: n.centroid[1] });
      }
    });
    if (pts.length < 2) {
      return null;
    }
    // Unwrap longitudes around Pacific antimeridian when span is large.
    var lons = pts.map(function (p) {
      return p.lon;
    });
    var minLon = Math.min.apply(null, lons);
    var maxLon = Math.max.apply(null, lons);
    if (maxLon - minLon > 180) {
      pts.forEach(function (p) {
        if (p.lon < 0) {
          p.lon += 360;
        }
      });
      lons = pts.map(function (p) {
        return p.lon;
      });
      minLon = Math.min.apply(null, lons);
      maxLon = Math.max.apply(null, lons);
    }
    var lats = pts.map(function (p) {
      return p.lat;
    });
    var minLat = Math.min.apply(null, lats);
    var maxLat = Math.max.apply(null, lats);
    var lonSpan = Math.max(0.01, maxLon - minLon);
    var latSpan = Math.max(0.01, maxLat - minLat);
    // Pad extent slightly so coastal nodes aren't on the rim.
    var padLon = lonSpan * 0.08;
    var padLat = latSpan * 0.08;
    minLon -= padLon;
    maxLon += padLon;
    minLat -= padLat;
    maxLat += padLat;
    lonSpan = maxLon - minLon;
    latSpan = maxLat - minLat;
    var out = {};
    pts.forEach(function (p) {
      out[p.iso] = {
        nx: (p.lon - minLon) / lonSpan,
        // SVG y grows downward; north (higher lat) → smaller y.
        ny: 1 - (p.lat - minLat) / latSpan
      };
    });
    return { positions: out, aspect: latSpan / lonSpan };
  }

  function gridFallbackPositions() {
    var nCount = nodes.length;
    var cols = Math.max(2, Math.ceil(Math.sqrt(nCount * 1.6)));
    var rows = Math.max(1, Math.ceil(nCount / cols));
    var out = {};
    nodes.forEach(function (n, i) {
      var col = i % cols;
      var row = Math.floor(i / cols);
      out[n.iso2] = {
        nx: (col + 0.5) / cols,
        ny: (row + 0.5) / rows
      };
    });
    return { positions: out, aspect: rows / cols };
  }

  function pickLayout() {
    if (includeTransit) {
      return centroidNormPositions() || gridFallbackPositions();
    }
    return eezNormPositions() || centroidNormPositions() || gridFallbackPositions();
  }

  function renderGraph(layout) {
    if (!svgHost) {
      return;
    }
    svgHost.textContent = '';
    var nCount = nodes.length;
    var width = Math.max(320, svgHost.clientWidth || 640);
    // Taller canvas for Pacific (~22) / Caribbean (~33); prefer EEZ aspect when known.
    var aspect = layout.aspect && layout.aspect > 0.25 && layout.aspect < 1.2 ? layout.aspect : 0.56;
    var height = Math.round(width * aspect);
    height = Math.max(460, Math.min(720, height));
    if (nCount >= 28) {
      height = Math.max(height, 600);
    } else if (nCount >= 18) {
      height = Math.max(height, 540);
    }

    var NODE_R = nCount <= 18 ? 22 : nCount <= 28 ? 18 : 16;
    var PAD = NODE_R + 16;
    svgHost.style.maxHeight = height + 'px';

    var positions = layout.positions || {};
    var rawHomes = nodes.map(function (n) {
      var p = positions[n.iso2];
      var nx = p ? p.nx : 0.5;
      var ny = p ? p.ny : 0.5;
      nx = Math.max(0, Math.min(1, nx));
      ny = Math.max(0, Math.min(1, ny));
      return {
        n: n,
        hx: PAD + nx * (width - PAD * 2),
        hy: PAD + ny * (height - PAD * 2)
      };
    });
    // Expand away from the cloud centroid so clustered islands get more gap
    // while roughly keeping EEZ/map relative placement.
    var cx = 0;
    var cy = 0;
    rawHomes.forEach(function (h) {
      cx += h.hx;
      cy += h.hy;
    });
    cx /= rawHomes.length;
    cy /= rawHomes.length;
    var spread = nCount >= 28 ? 1.45 : nCount >= 18 ? 1.38 : 1.28;
    var simNodes = rawHomes.map(function (h) {
      var hx = cx + (h.hx - cx) * spread;
      var hy = cy + (h.hy - cy) * spread;
      hx = Math.max(PAD, Math.min(width - PAD, hx));
      hy = Math.max(PAD, Math.min(height - PAD, hy));
      return {
        iso: h.n.iso2,
        label: h.n.iso2,
        name: h.n.name || '',
        transit: h.n.role === 'transit',
        hasIPv6Routes: !!h.n.has_ipv6_routes,
        homeX: hx,
        homeY: hy,
        x: hx,
        y: hy,
        vx: 0,
        vy: 0
      };
    });
    var byISO = {};
    simNodes.forEach(function (n) {
      byISO[n.iso] = n;
    });
    var simEdges = edges
      .map(function (e) {
        return { source: byISO[e.a], target: byISO[e.b], meta: e };
      })
      .filter(function (e) {
        return e.source && e.target;
      });

    var MIN_DIST = NODE_R * 2 + 28;
    // Prefer separation when map homes collide; still anchored to spread homes.
    var homePull = 0.07;
    var springK = 0.006;
    var charge = 900;

    var svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
    svg.setAttribute('width', '100%');
    svg.setAttribute('height', String(height));
    svg.setAttribute('role', 'img');
    svg.setAttribute(
      'aria-label',
      'Peering among economies: ' +
        edges.length +
        ' HE-visible peer pair' +
        (edges.length === 1 ? '' : 's') +
        ' (green IPv6, red IPv4, blue both)'
    );
    svgHost.appendChild(svg);

    var linkG = document.createElementNS('http://www.w3.org/2000/svg', 'g');
    linkG.setAttribute('class', 'peer-graph-links');
    svg.appendChild(linkG);
    var nodeG = document.createElementNS('http://www.w3.org/2000/svg', 'g');
    nodeG.setAttribute('class', 'peer-graph-nodes');
    svg.appendChild(nodeG);

    var linkEls = simEdges.map(function (link, idx) {
      var path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
      var v4 = !!link.meta.ipv4;
      var v6 = !!link.meta.ipv6;
      if (!v4 && !v6) {
        v6 = true;
      }
      var cls = 'peer-graph-link';
      if (v4 && v6) {
        cls += ' peer-graph-link--dual';
      } else if (v6) {
        cls += ' peer-graph-link--v6';
      } else {
        cls += ' peer-graph-link--v4';
      }
      path.setAttribute('class', cls);
      path.setAttribute('fill', 'none');
      if (v6) {
        linkG.appendChild(path);
      } else {
        linkG.insertBefore(path, linkG.firstChild);
      }
      return { el: path, e: link, idx: idx };
    });

    var nodeEls = simNodes.map(function (n) {
      var g = document.createElementNS('http://www.w3.org/2000/svg', 'g');
      var cls = 'peer-graph-node ';
      if (n.transit) {
        cls += 'peer-graph-node--transit';
      } else {
        cls += n.hasIPv6Routes ? 'peer-graph-node--v6' : 'peer-graph-node--v4';
      }
      g.setAttribute('class', cls);
      g.setAttribute('tabindex', '0');
      g.setAttribute('role', n.transit ? 'button' : 'link');
      g.setAttribute(
        'aria-label',
        n.transit
          ? 'Transit country ' +
              n.name +
              ' (' +
              n.label +
              '), not monitored. Activate to list HE-visible peer pairs.'
          : n.name +
              ' (' +
              n.label +
              ')' +
              (n.hasIPv6Routes ? ', HE-listed IPv6 routes' : ', no HE-listed IPv6 routes') +
              '. Activate to open economy page.'
      );
      g.dataset.iso = n.iso;

      var shape;
      if (n.transit) {
        shape = document.createElementNS('http://www.w3.org/2000/svg', 'rect');
        var side = NODE_R * 1.7;
        shape.setAttribute('x', String(-side / 2));
        shape.setAttribute('y', String(-side / 2));
        shape.setAttribute('width', String(side));
        shape.setAttribute('height', String(side));
        shape.setAttribute('rx', '4');
        shape.setAttribute('ry', '4');
      } else {
        shape = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
        shape.setAttribute('r', String(NODE_R));
      }
      shape.setAttribute('class', 'peer-graph-node__dot');
      var circle = shape;

      var text = document.createElementNS('http://www.w3.org/2000/svg', 'text');
      text.setAttribute('text-anchor', 'middle');
      text.setAttribute('dy', '0.35em');
      text.setAttribute('class', 'peer-graph-node__label');
      if (NODE_R < 22) {
        text.setAttribute('font-size', '8px');
      } else if (NODE_R < 26) {
        text.setAttribute('font-size', '9px');
      }
      text.textContent = n.label;

      var title = document.createElementNS('http://www.w3.org/2000/svg', 'title');
      title.textContent = n.transit
        ? n.name + ' (' + n.label + ') — transit country, not monitored'
        : n.name +
          ' (' +
          n.label +
          ')' +
          (n.hasIPv6Routes ? ' — IPv6 routes' : ' — no IPv6 routes');

      g.appendChild(title);
      g.appendChild(circle);
      g.appendChild(text);
      nodeG.appendChild(g);

      g.addEventListener('click', function (ev) {
        if (!n.transit && (ev.metaKey || ev.ctrlKey)) {
          window.location.href = '/country/' + n.iso;
          return;
        }
        selectISO(n.iso, !n.transit);
      });
      g.addEventListener('dblclick', function () {
        if (!n.transit) {
          window.location.href = '/country/' + n.iso;
        }
      });
      g.addEventListener('keydown', function (ev) {
        if (ev.key === 'Enter') {
          ev.preventDefault();
          if (n.transit) {
            selectISO(n.iso, false);
          } else {
            window.location.href = '/country/' + n.iso;
          }
        } else if (ev.key === ' ') {
          ev.preventDefault();
          selectISO(n.iso, false);
        }
      });

      return { el: g, n: n };
    });

    function pointOnCircle(from, toward, r) {
      var dx = toward.x - from.x;
      var dy = toward.y - from.y;
      var dist = Math.sqrt(dx * dx + dy * dy) || 1;
      return {
        x: from.x + (dx / dist) * r,
        y: from.y + (dy / dist) * r
      };
    }

    function bendControl(src, tgt, edgeIndex) {
      var mx = (src.x + tgt.x) / 2;
      var my = (src.y + tgt.y) / 2;
      var dx = tgt.x - src.x;
      var dy = tgt.y - src.y;
      var len = Math.sqrt(dx * dx + dy * dy) || 1;
      var nx = -dy / len;
      var ny = dx / len;
      var bias = (edgeIndex % 2 === 0 ? 1 : -1) * (8 + (edgeIndex % 3) * 4);
      return { x: mx + nx * bias, y: my + ny * bias };
    }

    function paint() {
      linkEls.forEach(function (L) {
        var src = L.e.source;
        var tgt = L.e.target;
        var ctrl = bendControl(src, tgt, L.idx);
        var p0 = pointOnCircle(src, ctrl, NODE_R);
        var p1 = pointOnCircle(tgt, ctrl, NODE_R);
        L.el.setAttribute(
          'd',
          'M ' +
            p0.x.toFixed(2) +
            ' ' +
            p0.y.toFixed(2) +
            ' Q ' +
            ctrl.x.toFixed(2) +
            ' ' +
            ctrl.y.toFixed(2) +
            ' ' +
            p1.x.toFixed(2) +
            ' ' +
            p1.y.toFixed(2)
        );
      });
      nodeEls.forEach(function (N) {
        N.el.setAttribute('transform', 'translate(' + N.n.x + ',' + N.n.y + ')');
      });
    }

    function tickForce(alpha) {
      var i, j, a, b, dx, dy, dist, f, overlap;
      for (i = 0; i < simNodes.length; i++) {
        a = simNodes[i];
        for (j = i + 1; j < simNodes.length; j++) {
          b = simNodes[j];
          dx = a.x - b.x;
          dy = a.y - b.y;
          dist = Math.sqrt(dx * dx + dy * dy) || 0.01;
          if (dist < MIN_DIST) {
            overlap = (MIN_DIST - dist) / dist;
            f = overlap * 0.9 * alpha;
            a.vx += dx * f;
            a.vy += dy * f;
            b.vx -= dx * f;
            b.vy -= dy * f;
          } else if (dist < MIN_DIST * 4) {
            f = ((charge * alpha) / (dist * dist)) * 0.55;
            a.vx += (dx / dist) * f;
            a.vy += (dy / dist) * f;
            b.vx -= (dx / dist) * f;
            b.vy -= (dy / dist) * f;
          }
        }
      }
      simEdges.forEach(function (e) {
        dx = e.target.x - e.source.x;
        dy = e.target.y - e.source.y;
        dist = Math.sqrt(dx * dx + dy * dy) || 0.01;
        f = ((dist - MIN_DIST * 2.5) / dist) * springK * alpha;
        e.source.vx += dx * f;
        e.source.vy += dy * f;
        e.target.vx -= dx * f;
        e.target.vy -= dy * f;
      });
      simNodes.forEach(function (n) {
        n.vx += (n.homeX - n.x) * homePull * alpha;
        n.vy += (n.homeY - n.y) * homePull * alpha;
        n.vx *= 0.75;
        n.vy *= 0.75;
        n.x += n.vx;
        n.y += n.vy;
        n.x = Math.max(PAD, Math.min(width - PAD, n.x));
        n.y = Math.max(PAD, Math.min(height - PAD, n.y));
      });
      paint();
    }

    paint();
    var frames = 0;
    var maxFrames = 140;
    function frame() {
      var alpha = 1 - frames / maxFrames;
      tickForce(0.35 + alpha * 0.7);
      frames++;
      if (frames < maxFrames) {
        requestAnimationFrame(frame);
      }
    }
    requestAnimationFrame(frame);

    var selectedISO = '';

    function clearHighlights() {
      nodeEls.forEach(function (N) {
        N.el.classList.remove('is-selected');
      });
    }

    function selectISO(iso, openOnReselect) {
      if (openOnReselect && selectedISO === iso && !isTransit(iso)) {
        window.location.href = '/country/' + iso;
        return;
      }
      selectedISO = iso;
      clearHighlights();
      nodeEls.forEach(function (N) {
        if (N.n.iso === iso) {
          N.el.classList.add('is-selected');
        }
      });
      linkEls.forEach(function (L) {
        var incident = L.e.meta.a === iso || L.e.meta.b === iso;
        if (includeTransit && !incident) {
          L.el.classList.add('peer-graph-link--dim');
        } else {
          L.el.classList.remove('peer-graph-link--dim');
        }
      });
      renderPairList(iso);
      if (!detailHost) {
        return;
      }
      var peerCount = 0;
      edges.forEach(function (e) {
        if (e.a !== iso && e.b !== iso) {
          return;
        }
        peerCount += e.pairs && e.pairs.length ? e.pairs.length : 1;
      });
      var title = (nameByISO[iso] || iso) + ' (' + iso + ')';
      if (isTransit(iso)) {
        detailHost.textContent =
          title +
          ' is a transit country, not a monitored economy. ' +
          (peerCount === 0
            ? 'No HE-visible peers with listed economies — see the list below.'
            : peerCount +
              ' ASN peer pair' +
              (peerCount === 1 ? '' : 's') +
              ' listed below.');
        return;
      }
      detailHost.textContent =
        title +
        '. ' +
        (peerCount === 0
          ? includeTransit
            ? 'No HE-visible peers among listed economies or transit countries — see the list below.'
            : 'No HE-visible peers among other monitored economies — see the list below.'
          : peerCount +
            ' ASN peer pair' +
            (peerCount === 1 ? '' : 's') +
            ' listed below. Select again or press Enter to open /country/' +
            iso +
            '.');
    }
  }

  function start() {
    renderGraph(pickLayout());
  }

  var eezRoot = document.getElementById('eez-map-root');
  if (eezRoot && eezRoot.querySelector('path[data-iso2]')) {
    start();
  } else if (eezRoot) {
    var done = false;
    function finish() {
      if (done) {
        return;
      }
      done = true;
      start();
    }
    eezRoot.addEventListener('eez-map-ready', finish);
    eezRoot.addEventListener('eez-map-failed', finish);
    setTimeout(finish, 2500);
  } else {
    start();
  }
})();
