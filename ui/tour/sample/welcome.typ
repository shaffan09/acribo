#set page(width: 148mm, height: 210mm, margin: 18mm)
#set text(size: 10.5pt)
#set heading(numbering: "1.")
#set math.equation(numbering: "(1)")

#align(center)[
  #text(size: 20pt, weight: "bold")[Welcome]

  This is your document. Change anything you like!
]

= Writing

Text is written as it is. Make it *bold* or _italic_, and leave a line empty to start a new paragraph.

- A dash starts a list.
- A plus sign starts a numbered list.

= Formulas

Formulas are written between dollar signs, such as $a^2 + b^2 = c^2$. With spaces inside of the dollar signs, they get their own line:

$ integral_0^infinity e^(-x^2) dif x = sqrt(pi) / 2 $ <gauss>

@gauss has a number, so you can refer to it.

= Tables

#figure(
  table(
    columns: 3,
    align: (left, center, center),
    table.header[*City*][*January*][*July*],
    [Lisbon], [12 °C], [24 °C],
    [Oslo], [−3 °C], [18 °C],
    [Nairobi], [20 °C], [17 °C],
  ),
  caption: [Average temperatures],
) <temperatures>

Try the visual editor to change @temperatures without writing code.
