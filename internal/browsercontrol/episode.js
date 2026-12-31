// The episode page and the persistent player can show different episodes.
// Inspect the destination and select its button in the same browser task.
(function (id, title, destination, verify, requireNavigation, status) {
  // Navigation has already validated the canonical /podcast/slug/showID/slug/episodeID URL.
  const show = destination.split("/")[5].toLowerCase();
  function episode(href, allowTranscript = false) {
    if (allowTranscript && /^https:\/\/pocketcasts\.com\/podcasts\/[^/]+\/[^/]+\/transcript\/?$/.test(href)) {
      href = href.replace(/\/transcript\/?$/, "");
    }
    const short = /^https:\/\/play\.pocketcasts\.com\/episode\/([^/?#]+)\/?$/.exec(href);
    if (short) return short[1].toLowerCase();
    const page = /^https:\/\/pocketcasts\.com\/(?:podcast\/[^/?#]+\/([\da-f-]+)\/[^/?#]+|podcasts\/([\da-f-]+))\/([^/?#]+)\/?$/i.exec(href);
    if (!page || !/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(page[1] || page[2])) return "";
    return (page[1] || page[2]).toLowerCase() === show ? page[3].toLowerCase() : "other podcast";
  }

  const entry = typeof navigation !== "undefined" && navigation.currentEntry;
  const origin = typeof performance !== "undefined" && performance.timeOrigin;
  // A reload can preserve the history entry while replacing the document.
  const documentID = entry && entry.id ? entry.id + ":" + origin : (!requireNavigation && origin ? String(origin) : "");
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
  const regions = document.querySelectorAll('main, [role="main"]');
  if (regions.length > 1) return miss;
  const main = regions[0];
  const visible = node => node.getClientRects().length &&
    (!node.checkVisibility || node.checkVisibility({visibilityProperty:true, opacityProperty:true}));
  const text = value => value.trim().replace(/\s+/g, " ");
  const headings = Array.from((main || document).querySelectorAll('h1, [role="heading"][aria-level="1"]')).filter(visible);
  if (headings.length !== 1) return miss;
  const heading = headings[0];
  if (main && (!text(title) || text(heading.innerText) !== text(title))) return miss;

  // A transcript belongs to the episode section, outside the title's action row.
  // Never follow it or use a link from the persistent player as page evidence.
  const row = heading.parentElement;
  for (let panel = row; panel && panel !== document.body && panel !== main; panel = panel.parentElement) {
    const links = Array.from(panel.querySelectorAll("a[href]"))
      .filter(a => !a.closest(".player-controls")).map(a => episode(a.href, !!main)).filter(Boolean);
    if (links.some(value => value !== id)) return miss;
    if (!links.length) continue;
    const buttons = Array.from((main ? row : panel).querySelectorAll("button")).filter(b => {
      if (b.closest(".player-controls") || !visible(b)) return false;
      const label = b.getAttribute("aria-label");
      if (label) return label === "Play episode";
      return main && b.getAttribute("data-kind") === "primary" && text(b.innerText) === "Play episode";
    });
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
