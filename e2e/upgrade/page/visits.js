function database() {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open("visits", 1);
    open.onupgradeneeded = () => open.result.createObjectStore("numbers");
    open.onerror = () => reject(open.error);
    open.onsuccess = () => {
      const change = open.result.transaction("numbers", "readwrite");
      const numbers = change.objectStore("numbers"), old = numbers.get("visits");
      let visits;
      old.onsuccess = () => numbers.put((visits = (old.result || 0) + 1), "visits");
      change.oncomplete = () => resolve(visits);
      change.onabort = () => reject(change.error);
    };
  });
}
(async () => {
  const visits = Number(localStorage.getItem("visits")) + 1;
  localStorage.setItem("visits", String(visits));
  const stored = await database().catch(String);
  await window.__GOURI__.invoke("seen", { page: location.href, localStorage: visits, indexedDB: stored });
})();
