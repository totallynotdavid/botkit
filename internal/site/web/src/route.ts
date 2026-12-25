import { createSignal } from "solid-js";

/** The first screen of the dashboard. */
export const HOME = "/dashboard";

const FEATURES = `${HOME}/features/`;

const read = () =>
  location.pathname.startsWith(FEATURES)
    ? decodeURIComponent(location.pathname.slice(FEATURES.length))
    : "";

const [feature, setFeature] = createSignal(read());

/** The feature whose page is open, or "" on the first screen. */
export { feature };

export const linkTo = (name: string) => FEATURES + encodeURIComponent(name);

/** Follows links between the pages without loading the app again. */
export function followLinks() {
  const onClick = (event: MouseEvent) => {
    const link = (event.target as Element).closest?.("a");
    const isPlain =
      event.button === 0 &&
      !(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey);

    if (!link || !isPlain || event.defaultPrevented) return;
    if (link.origin !== location.origin || link.hash) return;

    event.preventDefault();
    history.pushState(null, "", link.href);
    setFeature(read());
    scrollTo(0, 0);
  };
  const onBack = () => setFeature(read());

  if (!location.pathname.startsWith(HOME)) history.replaceState(null, "", HOME);

  document.addEventListener("click", onClick);
  addEventListener("popstate", onBack);

  return () => {
    document.removeEventListener("click", onClick);
    removeEventListener("popstate", onBack);
  };
}
