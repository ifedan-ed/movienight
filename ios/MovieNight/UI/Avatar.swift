import SwiftUI

/// A profile's avatar, drawn as the website draws it
/// (web/static/js/avatars.js): a rounded tile in the profile's colour with
/// one of the drawn faces, or the name's first letter. The server keeps only
/// the two names (avatar, colour); the drawings are copied here as the same
/// SVG shapes on a 100 x 100 box, drawn with SwiftUI paths (SVGPath below),
/// so the app, the website and the TV look the same. When the website gains
/// a face or a colour, add it here too.
struct AvatarView: View {
    let name: String
    let avatar: String
    let colour: String
    var size: CGFloat = 64

    var body: some View {
        let (a, b) = Avatars.colours[colour] ?? Avatars.colours["amber"]!
        ZStack {
            RoundedRectangle(cornerRadius: size * 0.22, style: .continuous)
                .fill(LinearGradient(colors: [Color(hex: a), Color(hex: b)], startPoint: UnitPoint(x: 0.25, y: 0), endPoint: UnitPoint(x: 0.75, y: 1)))
            if let face = Avatars.faces[avatar] {
                Canvas { ctx, box in
                    // The website's face sits at translate(14 14) scale(0.72).
                    let k = box.width / 100
                    ctx.scaleBy(x: k, y: k)
                    ctx.translateBy(x: 14, y: 14)
                    ctx.scaleBy(x: 0.72, y: 0.72)
                    for shape in face { shape.draw(in: &ctx) }
                }
            } else {
                Text(String((name.trimmingCharacters(in: .whitespaces).first ?? "?")).uppercased())
                    .font(.system(size: size * 0.46, weight: .heavy, design: .rounded))
                    .foregroundStyle(.white)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// One element of a face: an SVG path, circle, ellipse or rectangle, filled
/// or stroked.
struct FaceShape {
    enum Kind { case path(String), circle(CGFloat, CGFloat, CGFloat), ellipse(CGFloat, CGFloat, CGFloat, CGFloat), rect(CGFloat, CGFloat, CGFloat, CGFloat, CGFloat) }
    var kind: Kind
    var fill: Color? = .white
    var stroke: Color? = nil
    var lineWidth: CGFloat = 0
    var opacity: Double = 1

    func draw(in ctx: inout GraphicsContext) {
        let p: Path
        switch kind {
        case let .path(d): p = SVGPath.parse(d)
        case let .circle(cx, cy, r): p = Path(ellipseIn: CGRect(x: cx - r, y: cy - r, width: 2 * r, height: 2 * r))
        case let .ellipse(cx, cy, rx, ry): p = Path(ellipseIn: CGRect(x: cx - rx, y: cy - ry, width: 2 * rx, height: 2 * ry))
        case let .rect(x, y, w, h, rx): p = Path(roundedRect: CGRect(x: x, y: y, width: w, height: h), cornerRadius: rx)
        }
        var c = ctx
        c.opacity = opacity
        if let fill { c.fill(p, with: .color(fill)) }
        if let stroke { c.stroke(p, with: .color(stroke), style: StrokeStyle(lineWidth: lineWidth, lineCap: .round)) }
    }
}

enum Avatars {
    static let colours: [String: (String, String)] = [
        "red": ("#f2555a", "#b4232c"), "orange": ("#ff8a3d", "#c94f0c"), "amber": ("#f7c04a", "#d28a07"),
        "green": ("#3cc982", "#16834c"), "teal": ("#27c2b0", "#0b7a6e"), "blue": ("#5b82f0", "#2846b5"),
        "violet": ("#a46ee0", "#6a2ea3"), "pink": ("#f2609c", "#b51f66"),
    ]

    private static let ink = Color(red: 20 / 255, green: 14 / 255, blue: 30 / 255).opacity(0.82)
    private static func line(_ d: String, _ color: Color = ink, _ w: CGFloat) -> FaceShape {
        FaceShape(kind: .path(d), fill: nil, stroke: color, lineWidth: w)
    }

    static let faces: [String: [FaceShape]] = [
        "smile": [
            FaceShape(kind: .circle(34, 40, 7)), FaceShape(kind: .circle(66, 40, 7)),
            line("M27 60c6 12 40 12 46 0", .white, 7),
        ],
        "cat": [
            FaceShape(kind: .path("M22 30 30 10l16 16h8l16-16 8 20v26c0 18-14 30-28 30S22 74 22 56z")),
            FaceShape(kind: .circle(39, 50, 5), fill: ink), FaceShape(kind: .circle(61, 50, 5), fill: ink),
            FaceShape(kind: .path("M45 61h10l-5 6z"), fill: Color(hex: "#f48aa8")),
            line("M50 67v4M38 64H24M38 69l-13 5M62 64h14M62 69l13 5", ink, 2.6),
        ],
        "bear": [
            FaceShape(kind: .circle(27, 27, 12)), FaceShape(kind: .circle(73, 27, 12)),
            FaceShape(kind: .circle(27, 27, 5), fill: ink, opacity: 0.35), FaceShape(kind: .circle(73, 27, 5), fill: ink, opacity: 0.35),
            FaceShape(kind: .circle(50, 54, 32)), FaceShape(kind: .circle(39, 47, 4.6), fill: ink), FaceShape(kind: .circle(61, 47, 4.6), fill: ink),
            FaceShape(kind: .ellipse(50, 64, 12, 9), fill: ink, opacity: 0.18), FaceShape(kind: .path("M45 60h10l-5 5z"), fill: ink),
        ],
        "fox": [
            FaceShape(kind: .path("M16 18 40 36h20l24-18-4 34L50 88 20 52z")),
            FaceShape(kind: .path("M20 52 50 88l30-36-12 2-18 12-18-12z"), fill: ink, opacity: 0.12),
            FaceShape(kind: .circle(38, 52, 4.6), fill: ink), FaceShape(kind: .circle(62, 52, 4.6), fill: ink),
            FaceShape(kind: .path("M45 70h10l-5 6z"), fill: ink),
        ],
        "robot": [
            line("M50 12v10", .white, 5), FaceShape(kind: .circle(50, 11, 5)),
            FaceShape(kind: .rect(20, 24, 60, 54, 14)),
            FaceShape(kind: .rect(31, 40, 13, 13, 3.5), fill: ink), FaceShape(kind: .rect(56, 40, 13, 13, 3.5), fill: ink),
            line("M36 65h28", ink, 5),
            FaceShape(kind: .rect(12, 42, 8, 18, 3)), FaceShape(kind: .rect(80, 42, 8, 18, 3)),
        ],
        "rocket": [
            FaceShape(kind: .path("M50 10c16 10 22 30 18 52H32C28 40 34 20 50 10z")),
            FaceShape(kind: .circle(50, 38, 8), fill: ink, opacity: 0.75),
            FaceShape(kind: .path("M32 50 20 66l14-2zM68 50l12 16-14-2z")),
            FaceShape(kind: .path("M40 68c2 10 6 16 10 20 4-4 8-10 10-20z"), fill: Color(hex: "#ffd36b")),
        ],
        "star": [
            FaceShape(kind: .path("m50 10 11.8 24 26.4 3.8-19.1 18.6 4.5 26.3L50 70.3 26.4 82.7l4.5-26.3L11.8 37.8 38.2 34z")),
            FaceShape(kind: .circle(42, 46, 4), fill: ink), FaceShape(kind: .circle(58, 46, 4), fill: ink),
            line("M43 56c3 4 11 4 14 0", ink, 3.4),
        ],
        "ghost": [
            FaceShape(kind: .path("M22 86V46a28 28 0 0 1 56 0v40l-9.3-8-9.4 8-9.3-8-9.3 8-9.4-8z")),
            FaceShape(kind: .ellipse(40, 46, 5, 7), fill: ink), FaceShape(kind: .ellipse(60, 46, 5, 7), fill: ink),
            FaceShape(kind: .ellipse(50, 62, 5, 4), fill: ink, opacity: 0.8),
        ],
    ]
}

/// SVG path data ("M22 30 30 10l16 16h8 ... z") as a SwiftUI Path: the
/// commands the faces use (M, L, H, V, C, S, Q, A, Z, absolute and
/// relative), with implicit repeats ("M22 30 30 10" is a move then a line).
enum SVGPath {
    static func parse(_ d: String) -> Path {
        var p = Path()
        let tokens = tokenize(d)
        var i = 0
        var cmd: Character = "M"
        var cur = CGPoint.zero, start = CGPoint.zero, lastControl: CGPoint?
        func num() -> CGFloat {
            guard i < tokens.count, case let .number(v) = tokens[i] else { return 0 }
            i += 1
            return v
        }
        func hasNumber() -> Bool { i < tokens.count && { if case .number = tokens[i] { return true } else { return false } }() }
        while i < tokens.count {
            let before = i
            if case let .command(c) = tokens[i] { cmd = c; i += 1 }
            let rel = cmd.isLowercase
            func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint { rel ? CGPoint(x: cur.x + x, y: cur.y + y) : CGPoint(x: x, y: y) }
            switch cmd.uppercased().first! {
            case "M":
                cur = pt(num(), num()); start = cur; p.move(to: cur)
                cmd = rel ? "l" : "L" // further pairs are lines
                lastControl = nil
            case "L":
                cur = pt(num(), num()); p.addLine(to: cur); lastControl = nil
            case "H":
                let x = num(); cur = CGPoint(x: rel ? cur.x + x : x, y: cur.y); p.addLine(to: cur); lastControl = nil
            case "V":
                let y = num(); cur = CGPoint(x: cur.x, y: rel ? cur.y + y : y); p.addLine(to: cur); lastControl = nil
            case "C":
                let c1 = pt(num(), num()), c2 = pt(num(), num()), e = pt(num(), num())
                p.addCurve(to: e, control1: c1, control2: c2); cur = e; lastControl = c2
            case "S":
                let c1 = lastControl.map { CGPoint(x: 2 * cur.x - $0.x, y: 2 * cur.y - $0.y) } ?? cur
                let c2 = pt(num(), num()), e = pt(num(), num())
                p.addCurve(to: e, control1: c1, control2: c2); cur = e; lastControl = c2
            case "Q":
                let c = pt(num(), num()), e = pt(num(), num())
                p.addQuadCurve(to: e, control: c); cur = e; lastControl = nil
            case "A":
                let rx = num(), ry = num(), rot = num(), large = num() != 0, sweep = num() != 0
                let e = pt(num(), num())
                arc(&p, from: cur, to: e, rx: rx, ry: ry, rotation: rot, large: large, sweep: sweep)
                cur = e; lastControl = nil
            case "Z":
                p.closeSubpath(); cur = start; lastControl = nil
                // Numbers straight after a close start a new subpath.
                if hasNumber() { cmd = rel ? "m" : "M" }
            default:
                i += 1
            }
            // Malformed data that consumed nothing ends the path rather than looping.
            if i == before { break }
        }
        return p
    }

    private enum Token { case command(Character), number(CGFloat) }

    private static func tokenize(_ d: String) -> [Token] {
        var out: [Token] = []
        var numberText = ""
        func flush() { if let v = Double(numberText) { out.append(.number(CGFloat(v))) }; numberText = "" }
        for c in d {
            if c.isLetter && c != "e" {
                flush(); out.append(.command(c))
            } else if c == "-" {
                // A minus starts a new number unless it follows an exponent.
                if numberText.last == "e" { numberText.append(c) } else { flush(); numberText = "-" }
            } else if c == "." {
                // "4.5.5" is 4.5 and .5.
                if numberText.contains(".") { flush() }
                numberText.append(c)
            } else if c.isNumber || c == "e" {
                numberText.append(c)
            } else {
                flush()
            }
        }
        flush()
        return out
    }

    /// An SVG elliptical arc as cubic curves (the SVG spec's endpoint to
    /// centre conversion, F.6.5).
    private static func arc(_ p: inout Path, from a: CGPoint, to b: CGPoint, rx rx0: CGFloat, ry ry0: CGFloat, rotation: CGFloat, large: Bool, sweep: Bool) {
        var rx = abs(rx0), ry = abs(ry0)
        if rx == 0 || ry == 0 { p.addLine(to: b); return }
        let phi = rotation * .pi / 180
        let cosP = cos(phi), sinP = sin(phi)
        let dx = (a.x - b.x) / 2, dy = (a.y - b.y) / 2
        let x1 = cosP * dx + sinP * dy, y1 = -sinP * dx + cosP * dy
        let lambda = (x1 * x1) / (rx * rx) + (y1 * y1) / (ry * ry)
        if lambda > 1 { rx *= sqrt(lambda); ry *= sqrt(lambda) }
        let num = rx * rx * ry * ry - rx * rx * y1 * y1 - ry * ry * x1 * x1
        let den = rx * rx * y1 * y1 + ry * ry * x1 * x1
        var coef = sqrt(max(0, num / den))
        if large == sweep { coef = -coef }
        let cx1 = coef * rx * y1 / ry, cy1 = -coef * ry * x1 / rx
        let cx = cosP * cx1 - sinP * cy1 + (a.x + b.x) / 2
        let cy = sinP * cx1 + cosP * cy1 + (a.y + b.y) / 2
        func angle(_ ux: CGFloat, _ uy: CGFloat, _ vx: CGFloat, _ vy: CGFloat) -> CGFloat {
            let s: CGFloat = ux * vy - uy * vx < 0 ? -1 : 1
            let d = (ux * vx + uy * vy) / (sqrt(ux * ux + uy * uy) * sqrt(vx * vx + vy * vy))
            return s * acos(min(1, max(-1, d)))
        }
        let t1 = angle(1, 0, (x1 - cx1) / rx, (y1 - cy1) / ry)
        var dt = angle((x1 - cx1) / rx, (y1 - cy1) / ry, (-x1 - cx1) / rx, (-y1 - cy1) / ry)
        if !sweep && dt > 0 { dt -= 2 * .pi } else if sweep && dt < 0 { dt += 2 * .pi }
        let segments = max(1, Int(ceil(abs(dt) / (.pi / 2))))
        let step = dt / CGFloat(segments)
        let k = 4 / 3 * tan(step / 4)
        var t = t1
        for _ in 0..<segments {
            let c0 = cos(t), s0 = sin(t), c1 = cos(t + step), s1 = sin(t + step)
            func map(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
                CGPoint(x: cx + rx * x * cosP - ry * y * sinP, y: cy + rx * x * sinP + ry * y * cosP)
            }
            p.addCurve(to: map(c1, s1), control1: map(c0 - k * s0, s0 + k * c0), control2: map(c1 + k * s1, s1 - k * c1))
            t += step
        }
    }
}

extension Color {
    /// "#f5b73b" as a colour.
    init(hex: String) {
        let s = hex.trimmingCharacters(in: CharacterSet(charactersIn: "#"))
        let v = UInt64(s, radix: 16) ?? 0
        self.init(red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}
