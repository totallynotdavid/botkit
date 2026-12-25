package chrome

// These run in the page.
const (
	// settle waits for a page that draws itself after it has loaded. It then scrolls
	// down once, so that the page loads what it shows only then, and waits for its
	// fonts. It returns how high the page is.
	settle = `(async () => {
	const wait = (time) => new Promise((done) => setTimeout(done, time));
	const isEmpty = () => document.body.innerText.trim().length < 40 && !document.querySelector("img, svg, canvas, video");
	for (let tries = 0; tries < 16 && isEmpty(); tries++) await wait(250);
	for (let at = 0; at < Math.min(document.documentElement.scrollHeight, %d); at += innerHeight) {
		scrollTo(0, at);
		await wait(150);
	}
	scrollTo(0, 0);
	await document.fonts.ready;
	await wait(400);
	return { title: document.title, height: document.documentElement.scrollHeight };
})()`

	measure = `(async () => {
	await document.fonts.ready;
	await new Promise((done) => setTimeout(done, 100));
	const root = document.documentElement;
	return { title: document.title, width: root.scrollWidth, height: Math.ceil(root.getBoundingClientRect().height) };
})()`

	// findCut returns a little below the bottom of the first element of a selector, or 0
	// without one.
	findCut = `(() => {
	const last = document.querySelector(%q);
	return last ? Math.ceil(last.getBoundingClientRect().bottom + scrollY) + 12 : 0;
})()`

	// noteHeights and keepHeights go around a change of the height of the screen. What
	// is as high as the screen would grow with it.
	noteHeights = `globalThis.botkitHeights = [...document.querySelectorAll("body, body *")].slice(0, 20000).map((part) => {
	const { height, minHeight, maxHeight } = getComputedStyle(part);
	return [part, { "height": height, "min-height": minHeight, "max-height": maxHeight }];
}); 0`

	keepHeights = `(async () => {
	const wait = () => new Promise((done) => setTimeout(done, 100));
	await wait();
	const grown = botkitHeights.map(([part, before]) => {
		const now = getComputedStyle(part);
		return [part, Object.entries(before).filter(([name, size]) => now.getPropertyValue(name) !== size)];
	});
	for (const [part, sizes] of grown) {
		for (const [name, size] of sizes) part.style.setProperty(name, size, "important");
	}
	await wait();
})()`
)
