// The episode page and the persistent player can show different episodes.
// Inspect the destination and select its button in the same browser task.
(function (id, verify, requireNavigation, status) {
  function episode(href) {
    const short = /^https:\/\/play\.pocketcasts\.com\/episode\/([^/?#]+)\/?$/.exec(href);
    if (short) return short[1].toLowerCase();
    const page = /^https:\/\/pocketcasts\.com\/(?:podcast\/[^/?#]+\/([\da-f-]+)\/[^/?#]+|podcasts\/([\da-f-]+))\/([^/?#]+)\/?$/i.exec(href);
    if (!page || !/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(page[1] || page[2])) return "";
    return page[3].toLowerCase();
  }

  const entry = typeof navigation !== "undefined" && navigation.currentEntry;
  const origin = typeof performance !== "undefined" && performance.timeOrigin;
  const documentID = entry && entry.id || (!requireNavigation && origin ? String(origin) : "");
  const onTarget = episode(location.href) === id;
  if (verify) {
    const player = document.querySelector(".player-controls");
    const links = player ? Array.from(player.querySelectorAll("a[href]"), a => episode(a.href)).filter(Boolean) : [];
    const playing = onTarget && links.length > 0 && links.every(value => value === id) &&
      JSON.parse(status()).state === "playing";
    return JSON.stringify({documentID, playing});
  }

  const miss = '{"clicked":false,"clickedLabel":""}';
  if (!onTarget) return miss;
  if (!documentID) throw Error("Cannot identify the playback document");
  // Require a link identifying the episode in the same section as its heading.
  // Never pick a card from another episode or the global resume button.
  const headings = document.querySelectorAll('h1, [role="heading"][aria-level="1"]');
  if (headings.length !== 1) return miss;
  for (let panel = headings[0].parentElement; panel && panel !== document.body; panel = panel.parentElement) {
    const links = Array.from(panel.querySelectorAll("a[href]"))
      .filter(a => !a.closest(".player-controls")).map(a => episode(a.href)).filter(Boolean);
    if (links.some(value => value !== id)) return miss;
    if (!links.length) continue;
    const buttons = Array.from(panel.querySelectorAll('button[aria-label="Play episode"]'))
      .filter(b => !b.closest(".player-controls") && b.getClientRects().length);
    if (!buttons.length) continue;
    const button = buttons[0];
    if (buttons.length !== 1 || button.disabled || button.matches?.(":disabled") ||
        button.getAttribute("aria-disabled") === "true") return miss;
    const reply = JSON.stringify({__proto__:null, clicked:true, clickedLabel:"Play episode", documentID});
    button.click();
    return reply;
  }
  return miss;
})
