# internal/pdf — M22 (decision 0037), shared since M24 (decision 0039)
A minimal PDF writer: pages of any size (`Doc.NewPage(w, h)` in points; `A4W/A4H`, `MM`), text (`Page.Text`), filled
rectangles (`Rect`), lines (`Line`) and outlines (`Box`, dashed or not) in the four standard fonts (Helvetica, -Bold,
-Oblique, Courier: never embedded) with WinAnsi encoding (`WinAnsi` converts, with ASCII stand-ins for arrows and the
like; `Decode` gives back what the PDF shows; `TextWidth` from the AFM widths). Flate-compressed content streams.
Used by `internal/drdoc` (the recovery plan) and `internal/labels`. No dependency.
