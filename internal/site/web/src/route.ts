import { createSignal } from "solid-js";

const read = () => decodeURIComponent(location.pathname.slice(1));

const [feature, setFeature] = createSignal(read());

/** The feature whose page is open, or "" on the list. */
export { feature };

export const linkTo = (name: string) => `/${encodeURIComponent(name)}`;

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

  document.addEventListener("click", onClick);
  addEventListener("popstate", onBack);

  return () => {
    document.removeEventListener("click", onClick);
    removeEventListener("popstate", onBack);
  };
}
