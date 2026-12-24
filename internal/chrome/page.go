package chrome

// These run in the page.
const (
	// settle scrolls down once, so that the page loads what it shows only then, and
	// waits for its fonts. It returns how high the page is.
	settle = `(async () => {
	const wait = (time) => new Promise((done) => setTimeout(done, time));
	for (let at = 0; at < Math.min(document.documentElement.scrollHeight, %d); at += innerHeight) {
		scrollTo(0, at);
		await wait(150);
	}
	scrollTo(0, 0);
	await document.fonts.ready;
	await wait(400);
	return { title: document.title, height: document.documentElement.scrollHeight };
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
