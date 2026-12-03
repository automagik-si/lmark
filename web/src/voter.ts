const VOTER_STORAGE_KEY = "realism_bench_voter_id";

// getVoterID returns a stable anonymous per-browser voter ID so the server never repeats
// clips or A/B pairs you have already judged.
export function getVoterID(): string {
  try {
    const existing = window.localStorage.getItem(VOTER_STORAGE_KEY);
    if (existing && existing.length >= 8) {
      return existing;
    }
    const bytes = new Uint8Array(8);
    if (window.crypto && typeof window.crypto.getRandomValues === "function") {
      window.crypto.getRandomValues(bytes);
    } else {
      for (let i = 0; i < bytes.length; i++) {
        bytes[i] = Math.floor(Math.random() * 256);
      }
    }
    const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
    const id = `v_${hex}`;
    window.localStorage.setItem(VOTER_STORAGE_KEY, id);
    return id;
  } catch {
    return "anon-judge";
  }
}
