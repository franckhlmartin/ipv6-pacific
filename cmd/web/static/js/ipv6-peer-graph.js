/**
 * HE-visible IPv4/IPv6 peer graph among ASNs listed on the country BGP table.
 * Force layout spreads nodes across the full SVG (collision-aware).
 * Green = IPv6 only; red = IPv4 only; blue = IPv4+IPv6.
 */
(function () {
  'use strict';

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

  function pointOnCircle(from, toward, r) {
    var dx = toward.x - from.x;
    var dy = toward.y - from.y;
    var dist = Math.sqrt(dx * dx + dy * dy) || 1;
    return {
      x: from.x + (dx / dist) * r,
      y: from.y + (dy / dist) * r
    };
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
      t: t,
      qx: qx,
      qy: qy
    };
  }

  // Quadratic control point: starts near the midpoint, then bends away from
  // any third-party circles the chord would cross.
  function bendControl(src, tgt, edgeIndex) {
    var mx = (src.x + tgt.x) / 2;
    var my = (src.y + tgt.y) / 2;
    var dx = tgt.x - src.x;
    var dy = tgt.y - src.y;
    var len = Math.sqrt(dx * dx + dy * dy) || 1;
    var nx = -dy / len;
    var ny = dx / len;
    // Small unique lateral bias so parallel edges don't stack.
    var bias = (edgeIndex % 2 === 0 ? 1 : -1) * (10 + (edgeIndex % 4) * 4);
    var cx = mx + nx * bias;
    var cy = my + ny * bias;
    var clear = NODE_R + 16;
    var iter, i, n, hit, push, awayX, awayY, awayDist;

    for (iter = 0; iter < 5; iter++) {
      for (i = 0; i < simNodes.length; i++) {
        n = simNodes[i];
        if (n === src || n === tgt) {
          continue;
        }
        hit = distToSegment(n.x, n.y, src.x, src.y, tgt.x, tgt.y);
        if (hit.t > 0.08 && hit.t < 0.92 && hit.dist < clear) {
          awayX = cx - n.x;
          awayY = cy - n.y;
          awayDist = Math.sqrt(awayX * awayX + awayY * awayY) || 0.01;
          push = ((clear - hit.dist) / awayDist) * 0.9;
          cx += awayX * push;
          cy += awayY * push;
          // Prefer bending along the chord normal away from the obstacle.
          var side = (n.x - src.x) * ny - (n.y - src.y) * nx >= 0 ? 1 : -1;
          cx += nx * side * (clear - hit.dist) * 0.45;
          cy += ny * side * (clear - hit.dist) * 0.45;
        }
        // Also keep the control point itself clear of node disks.
        awayX = cx - n.x;
        awayY = cy - n.y;
        awayDist = Math.sqrt(awayX * awayX + awayY * awayY) || 0.01;
        if (awayDist < clear) {
          push = (clear - awayDist) / awayDist;
          cx += awayX * push;
          cy += awayY * push;
        }
      }
      cx = Math.max(PAD * 0.5, Math.min(width - PAD * 0.5, cx));
      cy = Math.max(PAD * 0.5, Math.min(height - PAD * 0.5, cy));
    }
    return { x: cx, y: cy };
  }

  function paint() {
    linkEls.forEach(function (L) {
      var src = L.e.source;
      var tgt = L.e.target;
      var ctrl = bendControl(src, tgt, L.idx);
      // Attach to circle rims, aiming toward the bend (looks more natural).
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
})();
