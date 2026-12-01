(function () {
  var dialog = document.getElementById('rpki-error-dialog');
  if (!dialog || typeof dialog.showModal !== 'function') {
    return;
  }

  var asnEl = document.getElementById('rpki-error-dialog-asn');
  var statEl = document.getElementById('rpki-error-dialog-stat');
  var bodyEl = document.getElementById('rpki-error-dialog-body');
  var closeBtn = dialog.querySelector('[data-rpki-error-close]');

  function openError(btn) {
    var asn = btn.getAttribute('data-rpki-asn') || '';
    var statURL = btn.getAttribute('data-rpki-stat-url') || 'https://stat.ripe.net/';
    var err = btn.getAttribute('data-rpki-error') || '';
    if (asnEl) {
      asnEl.textContent = asn || 'ASN';
    }
    if (statEl) {
      statEl.href = statURL;
    }
    if (bodyEl) {
      bodyEl.textContent = err;
    }
    dialog.showModal();
    if (closeBtn) {
      closeBtn.focus();
    }
  }

  document.addEventListener('click', function (ev) {
    var btn = ev.target.closest && ev.target.closest('.rpki-error-btn');
    if (!btn) {
      return;
    }
    ev.preventDefault();
    ev.stopPropagation();
    openError(btn);
  });

  if (closeBtn) {
    closeBtn.addEventListener('click', function () {
      dialog.close();
    });
  }

  dialog.addEventListener('click', function (ev) {
    if (ev.target === dialog) {
      dialog.close();
    }
  });
})();
