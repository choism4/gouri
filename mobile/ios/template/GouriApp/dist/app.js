// Proves the JS -> Swift -> Go -> JS invoke round trip.
// "ping" is the demo command registered in mobile/ios/gocore.
document.getElementById("ping").addEventListener("click", async () => {
  const out = document.getElementById("out");
  out.textContent = "invoking...";
  try {
    const result = await window.__GOURI__.invoke("ping", { msg: "hello" });
    out.textContent = "result: " + JSON.stringify(result);
  } catch (err) {
    out.textContent = "error: " + (err && err.message ? err.message : String(err));
  }
});
