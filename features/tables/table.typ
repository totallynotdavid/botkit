#let data = json("table.json")
#let ink = rgb("#1c2024")
#let muted = rgb("#60646c")
#let rule = rgb("#e3e5e8")
#let shade = rgb("#f3f4f6")

#set page(width: auto, height: auto, margin: 18pt, fill: white)
#set text(font: ("Noto Sans", "DejaVu Sans", "Noto Color Emoji"), size: 11pt, fill: ink)

#let columns = data.rows.at(0).len()
#let headed = data.columns.len() > 0
#let widest = calc.min(170pt, 640pt / columns)

// A column grows only to the widest cell, but a table of automatic columns on an
// automatic page never wraps. A long run with no space, such as a link, gets
// places to break.
#let cell(value, ..style) = {
  let breakable = value.replace(regex("\S{18,}"), run => run.text.clusters().join("\u{200b}"))
  let body = text(..style, breakable)

  box(width: calc.min(measure(body).width, widest), align(left, body))
}

#let heading(value) = cell(value, size: 10pt, weight: "bold", fill: muted)
#let body(index, value) = {
  if not headed and columns > 1 and calc.rem(index, columns) == 0 { cell(value, fill: muted) } else { cell(value) }
}

#context {
  let grid = table(
    columns: columns,
    stroke: (_, y) => if y > 0 { (top: 0.6pt + rule) },
    inset: (x: 10pt, y: 8pt),
    fill: (_, y) => if headed and y == 0 { shade },
    ..data.columns.map(heading),
    ..data.rows.flatten().enumerate().map(((index, value)) => body(index, value)),
  )
  let width = calc.max(measure(grid).width, 200pt)

  block(width: width, text(size: 15pt, weight: "bold", data.title))
  grid
  if data.note != "" { block(width: width, text(size: 9pt, fill: muted, data.note)) }
}
