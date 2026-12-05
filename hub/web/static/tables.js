// Filter boxes and click-to-sort headers for the UniFi statistics tables.
// A cell's data-k attribute, when present, is the value it sorts by.
document.querySelectorAll('input.filter').forEach(function (f) {
  f.addEventListener('input', function () {
    var q = f.value.toLowerCase();
    document.querySelectorAll('#' + f.dataset.t + ' tbody tr').forEach(function (r) {
      r.style.display = r.textContent.toLowerCase().indexOf(q) >= 0 ? '' : 'none';
    });
  });
});
document.querySelectorAll('table.net th').forEach(function (th) {
  th.addEventListener('click', function () {
    var table = th.closest('table'), body = table.tBodies[0];
    var i = Array.prototype.indexOf.call(th.parentNode.children, th);
    var asc = !th.classList.contains('asc');
    table.querySelectorAll('th').forEach(function (h) { h.classList.remove('asc', 'desc'); });
    th.classList.add(asc ? 'asc' : 'desc');
    function key(r) {
      var c = r.children[i], k = c.dataset.k !== undefined ? c.dataset.k : c.textContent.trim();
      return /^-?\d+(\.\d+)?$/.test(k) ? parseFloat(k) : k.toLowerCase();
    }
    Array.prototype.slice.call(body.rows).sort(function (x, y) {
      var a = key(x), b = key(y);
      return (a > b ? 1 : a < b ? -1 : 0) * (asc ? 1 : -1);
    }).forEach(function (r) { body.appendChild(r); });
  });
});
