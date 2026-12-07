(function () {
  var p = new URLSearchParams(location.search);
  var dark = p.get('theme') === 'dark';
  var root = document.documentElement;
  root.dataset.sailryDark = dark ? 'true' : 'false';
  root.style.colorScheme = dark ? 'dark' : 'light';
  var bg = p.get('bg') || '';
  var rawTokens = p.get('tokens');
  if (rawTokens && rawTokens.trim().startsWith('{')) {
    try {
      var t = JSON.parse(rawTokens);
      if (t && typeof t.background === 'string' && t.background.trim()) bg = t.background.trim();
    } catch (_) {}
  }
  if (!bg) bg = dark ? '#141414' : '#ffffff';
  root.style.setProperty('--sailry-bg', bg);
  root.style.background = bg;
})();
