// Applied before first paint so there is no light/dark flash.
(function () {
  var t = localStorage.getItem("theme");
  var dark = t === "dark" || (t !== "light" && matchMedia("(prefers-color-scheme: dark)").matches);
  if (dark) document.documentElement.classList.add("dark");
})();
