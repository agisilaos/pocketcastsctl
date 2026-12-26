package browsercontrol

import "fmt"

// actionLabels is also the supported-action boundary. Toggle prefers Pause
// before Play, using the same aliases as the explicit actions.
func actionLabels(action Action) []string {
	switch action {
	case ActionPlay:
		return []string{"Play", "Resume", "Play episode"}
	case ActionPause:
		return []string{"Pause", "Pause episode"}
	case ActionToggle:
		return append(actionLabels(ActionPause), actionLabels(ActionPlay)...)
	case ActionNext:
		return []string{"Next", "Next episode", "Skip", "Skip forward"}
	case ActionPrev:
		return []string{"Previous", "Previous episode", "Back", "Skip back"}
	default:
		return nil
	}
}

func jsClickByAriaLabels(labels []string) string {
	// Returns JSON string: {clicked, clickedLabel}
	// Labels vary between Pocket Casts builds. Keep the lookup inside the
	// persistent player controls so episode-card Play buttons are never clicked.
	return `(function(){
  function clickByLabels(labels){
    for (const label of labels){
      const btn = document.querySelector('.player-controls button[aria-label="'+label+'"]');
      if (!btn) continue;
      // A disabled episode control must not fall through to a seek button.
      if (btn.disabled || btn.matches?.(':disabled') ||
          btn.getAttribute?.('aria-disabled') === 'true') break;
      btn.click();
      return {__proto__:null, clicked:true, clickedLabel: label};
    }
    return {clicked:false, clickedLabel:""};
  }
  return JSON.stringify(clickByLabels(` + toJSArray(labels) + `));
})()`
}

// Fail before clicking if Dia cannot distinguish two tabs at the same URL.
const documentID = `(typeof navigation !== "undefined" && navigation.currentEntry
    ? navigation.currentEntry.id : "")`

// Prepare verification data before invoking page code. A click handler
// may replace JSON.stringify or install an inherited toJSON hook. Only
// pass through the original exact miss, never reserialize it.
func jsVerifiedClick(click string) string {
	return `(function(){
  const stringify = JSON.stringify;
  const parse = JSON.parse;
  const result = {__proto__:null, clicked:true, clickedLabel:"", before:parse(` + jsStatus() + `).state, documentID:` + documentID + `};
  if (!result.documentID) throw new Error("Cannot identify the playback document");
  const raw = ` + click + `;
  if (raw === '` + controlMiss + `') return raw;
  const reply = parse(raw);
  if (reply.clicked !== true) throw new Error("Uncertain click result");
  result.clickedLabel = reply.clickedLabel;
  return stringify(result);
})()`
}

func jsVerificationStatus() string {
	return `(function(){
  const state = JSON.parse(` + jsStatus() + `).state;
  return JSON.stringify({state:state, documentID:` + documentID + `});
})()`
}

func jsStatus() string {
	return `(function(){
  const snapshot = {state: "unknown"};

  function cleanText(value){
    return typeof value === "string" ? value.replace(/\s+/g, " ").trim() : "";
  }

  let hasIdentity = false;
  try {
    const metadata = typeof navigator !== "undefined" && navigator.mediaSession
      ? navigator.mediaSession.metadata
      : null;
    const episodeTitle = metadata ? cleanText(metadata.title) : "";
    const podcastTitle = metadata ? cleanText(metadata.album) : "";
    if (episodeTitle) snapshot.episode_title = episodeTitle;
    if (podcastTitle) snapshot.podcast_title = podcastTitle;
    hasIdentity = !!(episodeTitle || podcastTitle);
  } catch (_) {
    // Identity is optional; media evidence can still provide a useful state.
  }

  try {
    const media = document.querySelector("audio.audio");
    if (!media) {
      snapshot.state = hasIdentity ? "transition" : "no_episode";
      return JSON.stringify(snapshot);
    }

    const position = Number(media.currentTime);
    const duration = Number(media.duration);
    const readyState = Number(media.readyState);
    const source = cleanText(media.currentSrc || media.src || "");
    const hasPosition = Number.isFinite(position) && position > 0;
    const hasDuration = Number.isFinite(duration) && duration > 0;
    const hasMediaEvidence = hasIdentity || source || hasPosition || hasDuration;

    if (!hasMediaEvidence) {
      snapshot.state = "no_episode";
      return JSON.stringify(snapshot);
    }

    if (media.ended === true) {
      snapshot.state = "transition";
    } else if (typeof media.paused !== "boolean") {
      snapshot.state = "unknown";
    } else if (!media.paused && (media.seeking === true || (Number.isFinite(readyState) && readyState < 3))) {
      snapshot.state = "loading";
    } else {
      snapshot.state = media.paused ? "paused" : "playing";
    }

    if (Number.isFinite(position) && position >= 0) {
      snapshot.position_seconds = Math.floor(position);
    }
    if (hasDuration) {
      snapshot.duration_seconds = Math.floor(duration);
    }
    if (Number.isFinite(position) && position >= 0 && hasDuration) {
      const percent = Math.min(100, Math.max(0, position / duration * 100));
      snapshot.progress_percent = Math.round(percent * 10) / 10;
    }
  } catch (_) {
    // An incomplete Web Player DOM degrades to unknown with partial identity.
  }

  return JSON.stringify(snapshot);
})()`
}

func jsQueueList() string {
	// Best-effort: collect episode links currently visible in the page.
	// This works when "Up Next" is visible, but may include other episode links too.
	return `(function(){
  function visible(a){
    if (a.hidden) return false;
    if (a.checkVisibility) {
      return a.checkVisibility({checkOpacity:true, checkVisibilityCSS:true});
    }
    if (!a.getClientRects().length) return false;
    const style = getComputedStyle(a);
    return style.visibility === "visible" && style.opacity !== "0";
  }
  const anchors = Array.from(document.querySelectorAll('a[href*="/episode/"]'));
  const seen = new Set();
  const items = [];
  for (const a of anchors){
    if (!visible(a)) continue;
    const href = (a.href || a.getAttribute('href') || '').trim();
    const title = (a.textContent || '').replace(/\s+/g,' ').trim();
    const key = href + '|' + title;
    if (!href || seen.has(key)) continue;
    seen.add(key);
    items.push({title, href});
  }
  return JSON.stringify(items);
})()`
}

func toJSArray(ss []string) string {
	// safe enough for our fixed label strings
	out := "["
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf("%q", s)
	}
	out += "]"
	return out
}
