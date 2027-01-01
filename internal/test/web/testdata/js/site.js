// Read the escaped text after the browser test starts capturing console output.
document.addEventListener("DOMContentLoaded", function () {
  console.debug(document.getElementById("console-message").textContent);
});
