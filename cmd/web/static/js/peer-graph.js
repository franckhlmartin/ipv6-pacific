/**
 * Shared HE-visible IPv4/IPv6 peer graph.
 * Home page: economies (optional transit squares), EEZ/centroid layout.
 * Country page: in-economy ASNs, force layout.
 * Green edges = IPv6 only; red = IPv4 only; blue = dual.
 * Edges stay straight when clear, otherwise curve around other nodes.
 */
(function () {
  'use strict';

  function createEdgeRouter(ctx) {
    var NODE_R = ctx.NODE_R;
    var PAD = ctx.PAD;
    var width = ctx.width;
    var height = ctx.height;
    var nodes = ctx.simNodes;
    var SQUARE_HALF = NODE_R * 0.85;
    var CLEAR_PAD = 10;

    function nodeObstacleR(n) {
      return n.transit ? SQUARE_HALF * Math.SQRT2 : NODE_R;
    }

    function nodeClearR(n) {
      return nodeObstacleR(n) + CLEAR_PAD;
    }

    function pointOnNode(from, toward, node) {
      var dx = toward.x - from.x;
      var dy = toward.y - from.y;
      var dist = Math.sqrt(dx * dx + dy * dy) || 1;
      var ux = dx / dist;
      var uy = dy / dist;
      var t = node.transit
        ? SQUARE_HALF / Math.max(Math.abs(ux), Math.abs(uy), 0.001)
        : NODE_R;
      return {
        x: from.x + ux * t,
        y: from.y + uy * t
      };
    }

    function clampPoint(p) {
      return {
        x: Math.max(PAD * 0.4, Math.min(width - PAD * 0.4, p.x)),
        y: Math.max(PAD * 0.4, Math.min(height - PAD * 0.4, p.y))
      };
    }

    function pushOutOfNodes(p, src, tgt) {
      var guard, i, n, dx, dy, dist, clear;
      p = { x: p.x, y: p.y };
      for (guard = 0; guard < 5; guard++) {
        for (i = 0; i < nodes.length; i++) {
          n = nodes[i];
          if (n === src || n === tgt) {
            continue;
          }
          dx = p.x - n.x;
          dy = p.y - n.y;
          dist = Math.sqrt(dx * dx + dy * dy) || 0.01;
          clear = nodeClearR(n);
          if (dist < clear) {
            p.x = n.x + (dx / dist) * clear;
            p.y = n.y + (dy / dist) * clear;
          }
        }
      }
      return clampPoint(p);
    }

    function distToSegment(px, py, ax, ay, bx, by) {
      var abx = bx - ax;
      var aby = by - ay;
      var len2 = abx * abx + aby * aby || 1;
      var t = ((px - ax) * abx + (py - ay) * aby) / len2;
      t = Math.max(0, Math.min(1, t));
      var qx = ax + t * abx;
      var qy = ay + t * aby;
      return {
        dist: Math.sqrt((px - qx) * (px - qx) + (py - qy) * (py - qy)),
        t: t
      };
    }

    function quadPoint(p0, ctrl, p1, t) {
      var u = 1 - t;
      return {
        x: u * u * p0.x + 2 * u * t * ctrl.x + t * t * p1.x,
        y: u * u * p0.y + 2 * u * t * ctrl.y + t * t * p1.y
      };
    }

    function hitNodeAt(px, py, src, tgt) {
      var i, n, dx, dy;
      for (i = 0; i < nodes.length; i++) {
        n = nodes[i];
        if (n === src || n === tgt) {
          continue;
        }
        dx = px - n.x;
        dy = py - n.y;
        if (dx * dx + dy * dy < nodeClearR(n) * nodeClearR(n)) {
          return n;
        }
      }
      return null;
    }

    function segmentHitNode(a, b, src, tgt) {
      var i, n, hit;
      for (i = 0; i < nodes.length; i++) {
        n = nodes[i];
        if (n === src || n === tgt) {
          continue;
        }
        hit = distToSegment(n.x, n.y, a.x, a.y, b.x, b.y);
        if (hit.t > 0.04 && hit.t < 0.96 && hit.dist < nodeClearR(n)) {
          return n;
        }
      }
      return null;
    }

    function quadraticHitNode(p0, ctrl, p1, src, tgt) {
      var steps = 28;
      var i, p, hit;
      for (i = 2; i < steps - 1; i++) {
        p = quadPoint(p0, ctrl, p1, i / steps);
        hit = hitNodeAt(p.x, p.y, src, tgt);
        if (hit) {
          return hit;
        }
      }
      return null;
    }

    function cubicPoint(p0, c1, c2, p1, t) {
      var u = 1 - t;
      return {
        x:
          u * u * u * p0.x +
          3 * u * u * t * c1.x +
          3 * u * t * t * c2.x +
          t * t * t * p1.x,
        y:
          u * u * u * p0.y +
          3 * u * u * t * c1.y +
          3 * u * t * t * c2.y +
          t * t * t * p1.y
      };
    }

    function cubicHitNode(p0, c1, c2, p1, src, tgt) {
      var steps = 28;
      var i, p, hit;
      for (i = 2; i < steps - 1; i++) {
        p = cubicPoint(p0, c1, c2, p1, i / steps);
        hit = hitNodeAt(p.x, p.y, src, tgt);
        if (hit) {
          return hit;
        }
      }
      return null;
    }

    function sampleClearance(points, src, tgt) {
      var minGap = Infinity;
      var i, j, n, dx, dy, gap;
      for (i = 0; i < points.length; i++) {
        for (j = 0; j < nodes.length; j++) {
          n = nodes[j];
          if (n === src || n === tgt) {
            continue;
          }
          dx = points[i].x - n.x;
          dy = points[i].y - n.y;
          gap = Math.sqrt(dx * dx + dy * dy) - nodeClearR(n);
          if (gap < minGap) {
            minGap = gap;
          }
        }
      }
      return minGap;
    }

    function quadSamples(p0, ctrl, p1) {
      var pts = [];
      var i;
      for (i = 2; i < 27; i++) {
        pts.push(quadPoint(p0, ctrl, p1, i / 28));
      }
      return pts;
    }

    function cubicSamples(p0, c1, c2, p1) {
      var pts = [];
      var i;
      for (i = 2; i < 27; i++) {
        pts.push(cubicPoint(p0, c1, c2, p1, i / 28));
      }
      return pts;
    }

    function qPath(p0, ctrl, p1) {
      return (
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
    }

    function cPath(p0, c1, c2, p1) {
      return (
        'M ' +
        p0.x.toFixed(2) +
        ' ' +
        p0.y.toFixed(2) +
        ' C ' +
        c1.x.toFixed(2) +
        ' ' +
        c1.y.toFixed(2) +
        ' ' +
        c2.x.toFixed(2) +
        ' ' +
        c2.y.toFixed(2) +
        ' ' +
        p1.x.toFixed(2) +
        ' ' +
        p1.y.toFixed(2)
      );
    }

    function polyPath(pts) {
      var d = 'M ' + pts[0].x.toFixed(2) + ' ' + pts[0].y.toFixed(2);
      var i;
      for (i = 1; i < pts.length; i++) {
        d += ' L ' + pts[i].x.toFixed(2) + ' ' + pts[i].y.toFixed(2);
      }
      return d;
    }

    function chordSideVote(src, tgt, nx, ny) {
      var vote = 0;
      var i, n, hit, cross;
      for (i = 0; i < nodes.length; i++) {
        n = nodes[i];
        if (n === src || n === tgt) {
          continue;
        }
        hit = distToSegment(n.x, n.y, src.x, src.y, tgt.x, tgt.y);
        if (hit.t > 0.08 && hit.t < 0.92 && hit.dist < nodeClearR(n) + 8) {
          cross = (n.x - src.x) * ny - (n.y - src.y) * nx;
          vote += cross >= 0 ? 1 : -1;
        }
      }
      return vote;
    }

    function routeEdge(src, tgt, edgeIndex) {
      var dx = tgt.x - src.x;
      var dy = tgt.y - src.y;
      var len = Math.sqrt(dx * dx + dy * dy) || 1;
      var nx = -dy / len;
      var ny = dx / len;
      var mx = (src.x + tgt.x) / 2;
      var my = (src.y + tgt.y) / 2;
      var p0 = pointOnNode(src, tgt, src);
      var p1 = pointOnNode(tgt, src, tgt);
      var preferred = edgeIndex % 2 === 0 ? 1 : -1;
      var vote = chordSideVote(src, tgt, nx, ny);
      var sides, si, side, mag, maxBend, ctrl, c1, c2, hit, gap;
      var bestPath = '';
      var bestGap = -Infinity;
      var t1 = {
        x: src.x + dx * 0.33,
        y: src.y + dy * 0.33
      };
      var t2 = {
        x: src.x + dx * 0.67,
        y: src.y + dy * 0.67
      };

      if (!segmentHitNode(src, tgt, src, tgt)) {
        return polyPath([p0, p1]);
      }

      if (vote > 0) {
        preferred = -1;
      } else if (vote < 0) {
        preferred = 1;
      }
      sides = [preferred, -preferred];
      maxBend = Math.min(240, Math.max(48, len * 0.62));

      for (si = 0; si < sides.length; si++) {
        side = sides[si];
        for (mag = 14; mag <= maxBend; mag += 8) {
          ctrl = pushOutOfNodes(
            { x: mx + nx * side * mag, y: my + ny * side * mag },
            src,
            tgt
          );
          p0 = pointOnNode(src, ctrl, src);
          p1 = pointOnNode(tgt, ctrl, tgt);
          hit = quadraticHitNode(p0, ctrl, p1, src, tgt);
          if (!hit) {
            return qPath(p0, ctrl, p1);
          }
          gap = sampleClearance(quadSamples(p0, ctrl, p1), src, tgt);
          if (gap > bestGap) {
            bestGap = gap;
            bestPath = qPath(p0, ctrl, p1);
          }
        }
      }

      for (si = 0; si < sides.length; si++) {
        side = sides[si];
        for (mag = 18; mag <= maxBend; mag += 8) {
          c1 = pushOutOfNodes(
            { x: t1.x + nx * side * mag, y: t1.y + ny * side * mag },
            src,
            tgt
          );
          c2 = pushOutOfNodes(
            { x: t2.x + nx * side * mag, y: t2.y + ny * side * mag },
            src,
            tgt
          );
          p0 = pointOnNode(src, c1, src);
          p1 = pointOnNode(tgt, c2, tgt);
          hit = cubicHitNode(p0, c1, c2, p1, src, tgt);
          if (!hit) {
            return cPath(p0, c1, c2, p1);
          }
          gap = sampleClearance(cubicSamples(p0, c1, c2, p1), src, tgt);
          if (gap > bestGap) {
            bestGap = gap;
            bestPath = cPath(p0, c1, c2, p1);
          }
        }
      }

      return bestPath || polyPath([pointOnNode(src, tgt, src), pointOnNode(tgt, src, tgt)]);
    }
    return { routeEdge: routeEdge };
  }
  function bootCountryGraph() {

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
      path.setAttribute('stroke-linejoin', 'round');
      path.setAttribute('stroke-linecap', 'round');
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

    var router = createEdgeRouter({
      NODE_R: NODE_R,
      PAD: PAD,
      width: width,
      height: height,
      simNodes: simNodes
    });

    function paint() {
      linkEls.forEach(function (L) {
        L.el.setAttribute('d', router.routeEdge(L.e.source, L.e.target, L.idx));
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
  }
  function bootAsnGraph() {

  var data = window.__IPV6_PEER_GRAPH__;
  var root = document.getElementById('ipv6-peer-graph');
  if (!root || !data || !Array.isArray(data.nodes)) {
    return;
  }

  var nodes = data.nodes.slice();
  var edges = Array.isArray(data.edges) ? data.edges.slice() : [];
  var svgHost = root.querySelector('[data-peer-graph-svg]');
  var listHost = root.querySelector('[data-peer-graph-list]');
  var detailHost = root.querySelector('[data-peer-graph-detail]');
  var nameByAsn = {};
  nodes.forEach(function (n) {
    nameByAsn[n.asn_number] = n.name || n.asn || String(n.asn_number);
  });

  function asnLabel(n) {
    var name = nameByAsn[n];
    var base = 'AS' + n;
    if (name && String(name).trim() && String(name).trim() !== base) {
      return base + ' ' + String(name).trim();
    }
    return base;
  }

  function edgeFlags(e) {
    var v4 = !!e.ipv4;
    var v6 = !!e.ipv6;
    if (!v4 && !v6) {
      v6 = true; // legacy edges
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

  function pairText(e) {
    return asnLabel(e.a) + ' ↔ ' + asnLabel(e.b) + ' (' + edgeFamilyLabel(e) + ')';
  }

  if (listHost) {
    if (edges.length === 0) {
      listHost.textContent = 'No HE-visible IPv4/IPv6 peers among listed ASNs (with matching route announcements).';
    } else {
      var ul = document.createElement('ul');
      ul.className = 'peer-graph-pairs';
      edges.forEach(function (e) {
        var li = document.createElement('li');
        li.className = edgePairClass(e);
        li.textContent = pairText(e);
        ul.appendChild(li);
      });
      listHost.appendChild(ul);
    }
  }

  if (!svgHost || nodes.length < 2) {
    if (svgHost) {
      svgHost.hidden = true;
    }
    return;
  }

  var nCount = nodes.length;
  // Fixed height tiers by ASN count (not a smooth formula)—keeps dense economies usable.
  var height;
  if (nCount <= 8) {
    height = 280;
  } else if (nCount <= 20) {
    height = 360;
  } else if (nCount <= 40) {
    height = 480;
  } else if (nCount <= 70) {
    height = 640;
  } else if (nCount <= 100) {
    height = 800;
  } else {
    height = 960;
  }
  // Slightly smaller nodes when the set is large so disks fit the tier.
  var NODE_R = nCount <= 40 ? 28 : nCount <= 70 ? 24 : nCount <= 100 ? 20 : 18;
  var PAD = NODE_R + 8;

  var width = Math.max(320, svgHost.clientWidth || 640);
  svgHost.style.maxHeight = height + 'px';

  // Target spacing from canvas area so dense economies fill the box instead of clustering.
  var area = Math.max(1, (width - PAD * 2) * (height - PAD * 2));
  var ideal = Math.sqrt(area / nCount);
  var MIN_DIST = Math.max(NODE_R * 2 + 12, ideal * 0.9);
  var LINK_LEN = Math.max(MIN_DIST + 24, ideal * 1.15);
  var springK = nCount > 40 ? 0.012 : nCount > 20 ? 0.022 : 0.04;
  var homePull = nCount > 40 ? 0.028 : nCount > 20 ? 0.016 : 0.006;
  var charge = 1200 + nCount * 55;

  // Seed across the full canvas (jittered grid), not a tight circle.
  var cols = Math.max(2, Math.ceil(Math.sqrt(nCount * (width / height))));
  var rows = Math.max(1, Math.ceil(nCount / cols));
  var cellW = (width - PAD * 2) / cols;
  var cellH = (height - PAD * 2) / rows;

  var simNodes = nodes.map(function (n, i) {
    var col = i % cols;
    var row = Math.floor(i / cols);
    var jitterX = (Math.random() - 0.5) * cellW * 0.25;
    var jitterY = (Math.random() - 0.5) * cellH * 0.25;
    var hx = PAD + cellW * (col + 0.5) + jitterX;
    var hy = PAD + cellH * (row + 0.5) + jitterY;
    return {
      asn: n.asn_number,
      label: n.asn || asnLabel(n.asn_number),
      name: n.name || '',
      routesHint: n.peers_v6_total,
      hasIPv6Routes: !!n.has_ipv6_routes,
      transit: false,
      homeX: hx,
      homeY: hy,
      x: hx,
      y: hy,
      vx: 0,
      vy: 0
    };
  });
  var byAsn = {};
  simNodes.forEach(function (n) {
    byAsn[n.asn] = n;
  });
  var simEdges = edges
    .map(function (e) {
      return { source: byAsn[e.a], target: byAsn[e.b], meta: e };
    })
    .filter(function (e) {
      return e.source && e.target;
    });

  var svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
  svg.setAttribute('width', '100%');
  svg.setAttribute('height', String(height));
  svg.setAttribute('role', 'img');
  svg.setAttribute(
    'aria-label',
    'Peering among listed ASNs: ' + edges.length + ' HE-visible peer pair' + (edges.length === 1 ? '' : 's') + ' (green IPv6, red IPv4, blue both)'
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
    path.setAttribute('stroke-linejoin', 'round');
    path.setAttribute('stroke-linecap', 'round');
    // Draw IPv4 under IPv6/dual so green/blue stay more visible.
    if (v6) {
      linkG.appendChild(path);
    } else {
      linkG.insertBefore(path, linkG.firstChild);
    }
    return { el: path, e: link, idx: idx };
  });

  var nodeEls = simNodes.map(function (n) {
    var g = document.createElementNS('http://www.w3.org/2000/svg', 'g');
    g.setAttribute(
      'class',
      'peer-graph-node ' + (n.hasIPv6Routes ? 'peer-graph-node--v6' : 'peer-graph-node--v4')
    );
    g.setAttribute('tabindex', '0');
    g.setAttribute('role', 'button');
    g.setAttribute(
      'aria-label',
      n.label +
        ' ' +
        n.name +
        (n.hasIPv6Routes ? ', IPv6 routes announced' : ', no IPv6 routes')
    );
    g.dataset.asn = String(n.asn);

    var circle = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
    circle.setAttribute('r', String(NODE_R));
    circle.setAttribute('class', 'peer-graph-node__dot');

    var text = document.createElementNS('http://www.w3.org/2000/svg', 'text');
    text.setAttribute('text-anchor', 'middle');
    text.setAttribute('dy', '0.35em');
    text.setAttribute('class', 'peer-graph-node__label');
    if (NODE_R < 24) {
      text.setAttribute('font-size', NODE_R <= 18 ? '8px' : '9px');
    }
    text.textContent = n.label;

    var title = document.createElementNS('http://www.w3.org/2000/svg', 'title');
    title.textContent =
      n.label +
      (n.name ? ' — ' + n.name : '') +
      (n.hasIPv6Routes ? ' (IPv6 routes)' : ' (no IPv6 routes)');

    g.appendChild(title);
    g.appendChild(circle);
    g.appendChild(text);
    nodeG.appendChild(g);

    g.addEventListener('click', function () {
      selectAsn(n.asn);
    });
    g.addEventListener('keydown', function (ev) {
      if (ev.key === 'Enter' || ev.key === ' ') {
        ev.preventDefault();
        selectAsn(n.asn);
      }
    });

    return { el: g, n: n };
  });

  var router = createEdgeRouter({
    NODE_R: NODE_R,
    PAD: PAD,
    width: width,
    height: height,
    simNodes: simNodes
  });

  function paint() {
    linkEls.forEach(function (L) {
      L.el.setAttribute('d', router.routeEdge(L.e.source, L.e.target, L.idx));
    });
    nodeEls.forEach(function (N) {
      N.el.setAttribute('transform', 'translate(' + N.n.x + ',' + N.n.y + ')');
    });
  }

  function tickForce(alpha) {
    var i, j, a, b, dx, dy, dist, f, overlap;
    // Collision + long-range charge — scale up with ASN count so dense pages spread.
    for (i = 0; i < simNodes.length; i++) {
      a = simNodes[i];
      for (j = i + 1; j < simNodes.length; j++) {
        b = simNodes[j];
        dx = a.x - b.x;
        dy = a.y - b.y;
        dist = Math.sqrt(dx * dx + dy * dy) || 0.01;
        if (dist < MIN_DIST) {
          overlap = (MIN_DIST - dist) / dist;
          f = overlap * 0.75 * alpha;
          a.vx += dx * f;
          a.vy += dy * f;
          b.vx -= dx * f;
          b.vy -= dy * f;
        } else if (dist < ideal * 3.5) {
          f = ((charge * alpha) / (dist * dist)) * 0.55;
          a.vx += (dx / dist) * f;
          a.vy += (dy / dist) * f;
          b.vx -= (dx / dist) * f;
          b.vy -= (dy / dist) * f;
        }
      }
    }
    // Soft springs — weak on dense graphs so links don't collapse the layout.
    simEdges.forEach(function (e) {
      dx = e.target.x - e.source.x;
      dy = e.target.y - e.source.y;
      dist = Math.sqrt(dx * dx + dy * dy) || 0.01;
      f = ((dist - LINK_LEN) / dist) * springK * alpha;
      e.source.vx += dx * f;
      e.source.vy += dy * f;
      e.target.vx -= dx * f;
      e.target.vy -= dy * f;
    });
    // Anchor toward grid homes so nodes stay spread across the full canvas
    // (no center-of-mass gravity, which caused the dense cluster).
    simNodes.forEach(function (n) {
      n.vx += (n.homeX - n.x) * homePull * alpha;
      n.vy += (n.homeY - n.y) * homePull * alpha;
      n.vx *= 0.8;
      n.vy *= 0.8;
      n.x += n.vx;
      n.y += n.vy;
      n.x = Math.max(PAD, Math.min(width - PAD, n.x));
      n.y = Math.max(PAD, Math.min(height - PAD, n.y));
    });
    paint();
  }

  paint();
  var frames = 0;
  var maxFrames = nCount > 40 ? 280 : 220;
  function frame() {
    var alpha = 1 - frames / maxFrames;
    tickForce(0.4 + alpha * 0.9);
    frames++;
    if (frames < maxFrames) {
      requestAnimationFrame(frame);
    }
  }
  requestAnimationFrame(frame);

  function clearHighlights() {
    document.querySelectorAll('.bgphe-row--peer-hl').forEach(function (el) {
      el.classList.remove('bgphe-row--peer-hl');
    });
    nodeEls.forEach(function (N) {
      N.el.classList.remove('is-selected');
    });
  }

  function selectAsn(asn) {
    clearHighlights();
    var row = document.getElementById('asn-' + asn);
    if (row) {
      row.classList.add('bgphe-row--peer-hl');
      row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }
    nodeEls.forEach(function (N) {
      if (N.n.asn === asn) {
        N.el.classList.add('is-selected');
      }
    });
    if (!detailHost) {
      return;
    }
    var peers = [];
    edges.forEach(function (e) {
      var other = e.a === asn ? e.b : e.b === asn ? e.a : 0;
      if (!other) {
        return;
      }
      peers.push(asnLabel(other) + ' (' + edgeFamilyLabel(e) + ')');
    });
    var title = asnLabel(asn);
    var body =
      peers.length === 0
        ? 'No HE-visible peers among listed ASNs for this node.'
        : 'In-economy peers: ' + peers.join('; ');
    detailHost.textContent = title + '. ' + body;
  }
  }

  if (document.getElementById('country-peer-graph')) {
    bootCountryGraph();
  }
  if (document.getElementById('ipv6-peer-graph')) {
    bootAsnGraph();
  }
})();
