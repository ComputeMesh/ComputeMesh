#!/usr/bin/env python3
"""Draws the documentation's diagrams. Run: python3 docs-site/diagrams.py"""
import html
import pathlib
import textwrap

OUT = pathlib.Path(__file__).parent / "public"
W = 1120
BLUE, TEAL, SLATE, NAVY, RED = "#1257d6", "#0b7a75", "#475569", "#0f2a4a", "#b42318"
INK, MUTED, LINE = "#0f172a", "#526077", "#cbd5e1"
FONT = "Inter,-apple-system,'Segoe UI',Helvetica,Arial,sans-serif"

# Line icons on a 24 by 24 grid, drawn for this project.
ICONS = {
    "window": "M3 5h18v14H3zM3 9h18M6 7h.01M8.500 7h.01",
    "terminal": "M3 5h18v14H3zM7 9l3 3-3 3M12.500 15H17",
    "plug": "M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4",
    "bucket": "M4 6c0-1.700 3.600-3 8-3s8 1.300 8 3-3.600 3-8 3-8-1.300-8-3zM4 6l2 13c.3 1.200 3 2 6 2s5.700-.8 6-2l2-13",
    "api": "M8 8l-4 4 4 4M16 8l4 4-4 4M13.500 5l-3 14",
    "schedule": "M4 6h10M4 12h16M4 18h7M18 4v4M15 16v4",
    "policy": "M12 3l8 3v5c0 5-3.500 8.500-8 10-4.500-1.500-8-5-8-10V6zM8.500 12l2.500 2.500 4.500-5",
    "key": "M8 11a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM11 12l9-9M16 7l3 3",
    "db": "M4 6c0-1.700 3.600-3 8-3s8 1.300 8 3-3.600 3-8 3-8-1.300-8-3zM4 6v12c0 1.700 3.600 3 8 3s8-1.300 8-3V6M4 12c0 1.700 3.600 3 8 3s8-1.300 8-3",
    "chip": "M7 7h10v10H7zM10 10h4v4h-4zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4",
    "box": "M12 3l8 4.500v9L12 21l-8-4.500v-9zM4 7.500l8 4.500 8-4.500M12 12v9",
    "server": "M4 4h16v7H4zM4 13h16v7H4zM8 7.500h.01M8 16.500h.01M12 7.500h5M12 16.500h5",
    "user": "M12 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM4 21c.5-4 3.500-6 8-6s7.500 2 8 6",
    "mesh": "M12 3l7.500 4.500v9L12 21l-7.500-4.500v-9zM12 12l7.500-4.500M12 12v9M12 12L4.500 7.500",
    "filter": "M3 5h18l-7 8v6l-4 2v-8z",
    "lock": "M5 11h14v10H5zM8 11V8a4 4 0 0 1 8 0v3M12 15v2",
    "cluster": "M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM12 8v4M6 16v-4h12v4",
    "spark": "M12 3l2 7 7 2-7 2-2 7-2-7-7-2 7-2z",
    "relay": "M4 8h14l-4-4M20 16H6l4 4",
    "notebook": "M6 3h13v18H6zM3 7h5M3 12h5M3 17h5M11 8h5M11 12h5",
    "archive": "M3 4h18v5H3zM5 9v11h14V9M10 13h4",
    "globe": "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3.500 6 3.500 9s-.5 6-3.500 9c-3-3-3.500-6-3.500-9s.5-6 3.500-9",
}


def wrap(s, width, size=12.5, weight=400):
    return textwrap.wrap(s, int(width / (size * (.55 if weight > 500 else .515))))


def wrapped(*a):
    return len(wrap(*a))


class Diagram:
    def __init__(self, name, height, label, width=W):
        self.name, self.h, self.label, self.w, self.under, self.over = name, height, label, width, [], []

    def text(self, x, y, s, size=13, color=INK, weight=400, anchor="start", halo=False):
        edge = ' stroke="#fff" stroke-width="5" stroke-linejoin="round" paint-order="stroke"' if halo else ""
        self.over.append(f'<text x="{x}" y="{y}" font-size="{size}" fill="{color}" font-weight="{weight}" text-anchor="{anchor}"{edge}>{html.escape(s)}</text>')

    def rect(self, x, y, w, h, fill="#fff", stroke=LINE, r=8, dash="", width=1.2, top=False):
        d = f' stroke-dasharray="{dash}"' if dash else ""
        (self.over if top else self.under).append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{r}" fill="{fill}" stroke="{stroke}" stroke-width="{width}"{d}/>')

    def icon(self, x, y, size, name, color):
        k = size * .58 / 24
        o = size * .21
        self.over.append(f'<rect x="{x}" y="{y}" width="{size}" height="{size}" rx="{round(size * .16, 1)}" fill="{color}"/>'
                         f'<path transform="translate({x + o:.1f} {y + o:.1f}) scale({k:.3f})" d="{ICONS[name]}" fill="none" stroke="#fff" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>')

    def zone(self, x, y, w, h, label, color, icon, fill="#fff", dash=""):
        """A labelled boundary, with its icon in the corner."""
        self.rect(x, y, w, h, fill, color, 4, dash, 1.6)
        self.icon(x, y, 30, icon, color)
        self.text(x + 40, y + 20, label, 14, color, 650)

    def node(self, cx, y, icon, title, sub="", color=BLUE):
        """An icon with its name below, 100 high."""
        self.icon(cx - 27, y, 54, icon, color)
        self.text(cx, y + 74, title, 14, INK, 650, "middle", True)
        for i, line in enumerate(sub.split("\n") if sub else []):
            self.text(cx, y + 91 + 16 * i, line, 12.5, MUTED, 400, "middle", True)

    def bar(self, x, y, w, h, icon, title, sub, color=BLUE):
        self.rect(x, y, w, h, "#fff", LINE)
        self.icon(x + 12, y + (h - 40) / 2, 40, icon, color)
        self.text(x + 64, y + h / 2 - 3, title, 14, INK, 650)
        self.text(x + 64, y + h / 2 + 15, sub, 12.5, MUTED)

    def line(self, pts, color=BLUE, both=False, dash="", width=1.8, end=True):
        """A path with square turns, and solid arrowheads."""
        def head(a, b):
            (x0, y0), (x, y) = a, b
            dx, dy = (x > x0) - (x < x0), (y > y0) - (y < y0)
            back = (x - 10 * dx, y - 10 * dy)
            self.over.append(f'<path d="M{x} {y}L{back[0] - 5 * dy} {back[1] - 5 * dx}L{back[0] + 5 * dy} {back[1] + 5 * dx}z" fill="{color}"/>')
            return x - 8 * dx, y - 8 * dy
        p = list(pts)
        if end:
            p[-1] = head(pts[-2], pts[-1])
        if both:
            p[0] = head(pts[1], pts[0])
        d = f' stroke-dasharray="{dash}"' if dash else ""
        self.under.append(f'<path d="M{"L".join(f"{x} {y}" for x, y in p)}" fill="none" stroke="{color}" stroke-width="{width}" stroke-linejoin="round"{d}/>')

    def points(self, x, y, items, color=BLUE, gap=27, size=13.5):
        """A list with small dots."""
        for i, t in enumerate(items):
            self.over.append(f'<circle cx="{x}" cy="{y + i * gap - 4.5}" r="3" fill="{color}"/>')
            self.text(x + 15, y + i * gap, t, size, INK)

    def para(self, x, y, s, width, size=12.5, color=MUTED, weight=400, anchor="start", gap=16):
        """Text on as many lines as it needs; returns how many."""
        lines = wrap(s, width, size, weight)
        for i, t in enumerate(lines):
            self.text(x, y + i * gap, t, size, color, weight, anchor)
        return len(lines)

    def step(self, x, y, n, color=NAVY):
        self.over.append(f'<circle cx="{x}" cy="{y}" r="11.5" fill="{color}" stroke="#fff" stroke-width="2"/>')
        self.text(x, y + 4.4, str(n), 12.5, "#fff", 700, "middle")

    def legend(self, y, steps, columns=2):
        rows = -(-len(steps) // columns)
        for i, s in enumerate(steps):
            x, yy = 34 + (i // rows) * (W - 40) / columns, y + (i % rows) * 30
            self.step(x, yy, i + 1)
            self.text(x + 20, yy + 4.5, s, 13.5, INK)

    def legend_at(self, x, y, steps):
        """Numbered notes below each other."""
        for i, s in enumerate(steps):
            self.step(x, y + i * 30, i + 1)
            self.text(x + 20, y + i * 30 + 4.5, s, 13.5, INK)

    def key(self, x, y, items):
        """Says what each kind of line means."""
        for label, color, dash in items:
            self.line([(x, y), (x + 34, y)], color, dash=dash, width=2.4)
            self.text(x + 44, y + 4.5, label, 12.5, MUTED)
            x += 62 + 6.8 * len(label)

    def save(self):
        label = html.escape(self.label, quote=True)
        (OUT / f"{self.name}.svg").write_text(
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {self.w} {self.h}" width="{self.w}" height="{self.h}" role="img" aria-label="{label}" font-family="{FONT}">'
            f'<title>{label}</title><rect width="{self.w}" height="{self.h}" fill="#fff"/>\n' + "\n".join(self.under + self.over) + "\n</svg>\n")


CONTROL, DATA = ("Control: what to run, status, billing", BLUE, ""), ("Job files", TEAL, "")


def overview():
    d = Diagram("arch-overview", 640, "Architecture: consumers and provider machines both connect to the ComputeMesh control plane, and job files go directly between the consumer's storage and the machine")
    d.zone(20, 20, 250, 480, "Consumer company", SLATE, "user", "#fafbfc")
    d.zone(350, 20, 380, 350, "ComputeMesh control plane", BLUE, "mesh", "#f6f9ff")
    d.zone(810, 20, 290, 480, "Provider company", SLATE, "server", "#fafbfc")
    d.node(145, 76, "window", "Web console", "and command line")
    d.node(145, 208, "plug", "API and MCP", "CI/CD, AI assistants")
    d.node(145, 372, "bucket", "Object storage", "S3 compatible", TEAL)
    d.bar(376, 72, 328, 64, "api", "Web app and API", "HTTPS entry point")
    for cx, y, i, t, s in ((455, 160, "schedule", "Scheduler", "matches jobs"), (625, 160, "policy", "Policy and billing", "agreements, prices"),
                           (455, 264, "key", "Sign-in", "OpenID Connect"), (625, 264, "db", "Database", "PostgreSQL")):
        d.node(cx, y, i, t, s, BLUE if y < 200 else SLATE)
    d.line([(178, 103), (376, 103)])
    d.line([(178, 235), (310, 235), (310, 122), (376, 122)])
    d.rect(832, 72, 104, 406, "#fff", LINE)
    d.node(884, 200, "chip", "Agent", "connects\noutwards only", NAVY)
    d.zone(962, 150, 118, 250, "", NAVY, "lock", "#f5f7fa", "5 4")
    d.text(1000, 170, "Isolated", 13, NAVY, 650)
    d.node(1021, 212, "box", "Container", "one VM or\nsandbox per job", NAVY)
    d.line([(832, 103), (704, 103)])
    d.line([(936, 275), (962, 275)], NAVY)
    d.line([(178, 399), (832, 399)], TEAL, True, width=3)
    d.text(540, 426, "Job files go directly. They do not pass through ComputeMesh.", 13.500, TEAL, 650, "middle")
    d.step(294, 103, 1), d.step(770, 103, 2), d.step(949, 252, 3), d.step(294, 399, 4)
    d.key(350, 480, (CONTROL, DATA))
    d.legend(538, ["The consumer describes the job: image, size and rules.", "The agent asks for work. Nothing connects into the provider.",
                   "The agent runs the job in a fresh, isolated environment.", "Input and result move with short-lived links."])
    d.text(34, 618, "Shown: signal-only mode, as on computemesh.io. A self-hosted server can also carry job files itself.", 12.5, MUTED)
    d.save()


def data():
    d = Diagram("arch-data", 474, "Where job data goes in signal-only mode and in default mode")
    for x, name, sub, color, direct in ((20, "Signal-only mode", "computemesh.io, or your own server", BLUE, True), (570, "Default mode", "your own server only", SLATE, False)):
        d.zone(x, 20, 530, 434, name, color, "mesh" if direct else "server", "#f8fbff" if direct else "#fafbfc")
        d.text(x + 510, 40, sub, 12.5, MUTED, 400, "end")
        a, m, b = x + 90, x + 265, x + 440
        d.node(m, 72, "mesh", "ComputeMesh", "")
        d.node(a, 218, "bucket", "You, your storage" if direct else "You", "" if direct else "upload and download", TEAL)
        d.node(b, 218, "chip", "Provider machine", "", NAVY)
        if direct:
            d.line([(a, 214), (a, 99), (m - 31, 99)])
            d.line([(b, 214), (b, 99), (m + 31, 99)])
            d.line([(a + 31, 245), (b - 31, 245)], TEAL, True, width=3)
            d.text(m, 272, "files, directly", 13, TEAL, 650, "middle")
            d.text(a + 8, 90, "job request", 12.5, BLUE)
            d.text(b - 8, 90, "status", 12.5, BLUE, 400, "end")
        else:
            d.line([(a, 214), (a, 99), (m - 31, 99)], TEAL, True, width=3)
            d.line([(b, 214), (b, 99), (m + 31, 99)], TEAL, True, width=3)
            d.text(a + 8, 90, "files and logs", 12.5, TEAL, 650)
            d.text(b - 8, 90, "files and logs", 12.5, TEAL, 650, "end")
        d.rect(x + 20, 326, 490, 110, "#fff")
        d.text(x + 36, 350, "What the ComputeMesh server holds", 13, INK, 650)
        for i, t in enumerate(("Job name, image, command, size, times and price", "Your storage key, encrypted", "Logs, only for jobs where you choose to keep them") if direct else
                              ("The same, plus input files, results and logs", "Each file up to 100 MB", "Larger files use your own storage, as on the left")):
            d.text(x + 36, 373 + 21 * i, t, 13, MUTED)
    d.save()


def job():
    d = Diagram("arch-job", 640, "The nine steps of a job between the consumer, their storage, ComputeMesh and the provider machine")
    lanes = {"c": 120, "s": 390, "m": 680, "p": 980}
    for k, i, t, color in (("c", "user", "Consumer", SLATE), ("s", "bucket", "Consumer's storage", TEAL), ("m", "mesh", "ComputeMesh", BLUE), ("p", "chip", "Provider machine", NAVY)):
        x = lanes[k]
        d.rect(x - 100, 20, 200, 58, "#fff")
        d.icon(x - 90, 30, 38, i, color)
        d.text(x - 42, 54, t, 14, INK, 650)
        d.line([(x, 78), (x, 616)], LINE, dash="4 5", width=1.4, end=False)
    d.rect(973, 268, 14, 262, "#dbe6fb", BLUE, 3)
    steps = [("c", "s", "Put the input file in your storage", TEAL), ("c", "m", "Submit the job: image, size, rules", BLUE), ("p", "m", "Ask for work", BLUE),
             ("m", "p", "Job, lease and short-lived links", BLUE), ("p", "s", "Fetch the input", TEAL), None, ("p", "s", "Write the result", TEAL),
             ("p", "m", "Report time used", BLUE), ("m", "c", "Job finished, usage billed", BLUE)]
    for i, s in enumerate(steps):
        y = 118 + i * 56
        if s is None:
            d.rect(838, y - 23, 270, 46, "#f5f7fa", NAVY, 6, top=True)
            d.text(866, y - 3, "Run in a fresh VM or sandbox", 13.500, INK, 650)
            d.text(866, y + 14, "The lease is renewed while it runs", 12.5, MUTED)
            d.step(838, y, i + 1)
            continue
        a, b, label, color = s
        x0, x1 = lanes[a], lanes[b]
        sign = 1 if x1 > x0 else -1
        d.line([(x0 + (7 * sign if a == "p" and i > 2 else 0), y), (x1 - (7 if b == "p" else 0) * sign, y)], color, width=2.6 if color == TEAL else 1.8)
        d.step(x0 + 26 * sign, y, i + 1)
        lo, hi = min(x0, x1), max(x0, x1)
        mid = (lo + hi) / 2 if hi - lo < 350 else (lo + 140 if sign > 0 else hi - 145)
        d.text(mid + 8 * sign, y - 9, label, 13.500, INK, 500, "middle", True)
    d.save()


def network():
    d = Diagram("arch-network", 432, "What each kind of workload can reach on the network, and what can reach it")
    cols = (("box", "Jobs and notebooks", "VM or gVisor", ("Nothing", 1), ("None", 1), "Any machine you may use", BLUE),
            ("terminal", "Pods with SSH", "VM or gVisor", ("Nothing by default", 1), ("One port, your key only", 0), "Machines that offer SSH", BLUE),
            ("spark", "AI agents and CI builds", "Container", ("All the machine reaches", 0), ("None", 1), "Your own machines only", NAVY),
            ("cluster", "Rented clusters", "VM of its own", ("Internet only", 0), ("None", 1), "Providers who allow it", TEAL))
    w = 262
    for i, (icon, title, iso, out, into, where, color) in enumerate(cols):
        x = 20 + i * (w + 10.67)
        d.rect(x, 20, w, 350, "#fff", LINE, 8)
        d.rect(x, 20, w, 4, color, color, 2)
        d.icon(x + 18, 42, 44, icon, color)
        d.text(x + 74, 61, title, 14.5, INK, 650)
        d.text(x + 74, 80, iso, 12.5, MUTED)
        for j, (name, value) in enumerate((("Can reach", out), ("Incoming connections", into), ("Runs on", (where, None)))):
            y = 108 + j * 86
            d.line([(x + 18, y), (x + w - 18, y)], "#e2e8f0", width=1, end=False)
            d.text(x + 18, y + 25, name, 12.5, MUTED)
            closed = value[1]
            if closed is None:
                d.text(x + 18, y + 53, value[0], 14, INK, 650)
                continue
            d.icon(x + 18, y + 36, 22, "lock" if closed else "globe", BLUE if closed else SLATE)
            d.text(x + 48, y + 52, value[0], 14, INK, 650)
    d.text(W / 2, 404, "The machine's own agent only connects outwards. SSH is the one exception, and only where the owner offers it.", 13.5, INK, 500, "middle")
    d.save()


def placement():
    d = Diagram("arch-placement", 372, "Placement: a job's rules are compared with each machine's location, latency and protection")
    d.zone(20, 60, 236, 244, "Your job", SLATE, "user", "#fafbfc")
    for i, (a, b) in enumerate((("Location", "EU only"), ("Longest latency", "50 ms"), ("Protection", "Virtual machine"))):
        y = 108 + i * 62
        d.rect(38, y, 200, 50)
        d.text(52, y + 20, a, 12.5, MUTED)
        d.text(52, y + 38, b, 14, INK, 650)
    d.node(400, 145, "filter", "Placement", "every rule must match")
    d.line([(256, 172), (369, 172)])
    d.line([(431, 172), (540, 172)])
    d.zone(540, 20, 560, 324, "Partner machines", SLATE, "server", "#fafbfc")
    for i, (name, sub, ms, ok) in enumerate((("In your city", "Germany, virtual machine", "12 ms", True), ("In your region", "Netherlands, virtual machine", "38 ms", True), ("Far away", "Outside the EU", "140 ms", False))):
        y = 66 + i * 90
        color = TEAL if ok else SLATE
        d.rect(560, y, 520, 74, "#fff" if ok else "#f1f5f9", LINE)
        d.icon(576, y + 16, 42, "server", color)
        d.text(634, y + 34, name, 14.5, INK, 650)
        d.text(634, y + 53, sub, 12.5, MUTED)
        d.text(892, y + 43, ms, 17, color, 700, "end")
        d.rect(920, y + 23, 142, 28, "#e6f4f1" if ok else "#fdecea", "none", 14)
        d.text(991, y + 42, "Can run the job" if ok else "Filtered out", 13, color if ok else RED, 650, "middle")
    d.text(20, 340, "The figures are examples.", 12.5, MUTED)
    d.save()


def ssh():
    d = Diagram("arch-ssh", 474, "SSH: the consumer connects straight to a pod on the provider's machine; ComputeMesh only passes on the address and the machine's host key")
    d.zone(20, 180, 250, 190, "Consumer", SLATE, "user", "#fafbfc")
    d.node(145, 236, "terminal", "ssh", "your private key stays here")
    d.zone(400, 20, 260, 116, "ComputeMesh", BLUE, "mesh", "#f6f9ff")
    d.text(530, 78, "Passes on the address", 14, INK, 650, "middle")
    d.text(530, 99, "and the machine's host key", 14, INK, 650, "middle")
    d.zone(400, 180, 700, 190, "Provider company", SLATE, "server", "#fafbfc")
    d.node(530, 236, "policy", "Firewall", "one open port", SLATE)
    d.node(740, 236, "chip", "Agent", "accepts only the job's key", NAVY)
    d.zone(890, 200, 190, 152, "Isolated", NAVY, "lock", "#f5f7fa", "5 4")
    d.node(985, 242, "box", "Your pod", "never the machine itself", NAVY)
    d.line([(178, 263), (499, 263)], TEAL, width=3)
    d.line([(561, 263), (709, 263)], TEAL, width=3)
    d.line([(771, 263), (954, 263)], TEAL, width=3)
    d.line([(740, 232), (740, 78), (660, 78)])
    d.line([(400, 78), (145, 78), (145, 180)])
    d.step(740, 150, 1), d.step(272, 78, 2), d.step(335, 263, 3), d.step(835, 263, 4)
    d.legend(410, ["The agent reports the machine's host key.", "You see the address and host key on the job's page.",
                   "You connect directly. ComputeMesh carries no traffic.", "The agent opens a shell inside the pod only."])
    d.save()


def session():
    d = Diagram("arch-session", 396, "A notebook session is relayed by the server over a connection that the machine opened")
    d.zone(20, 20, 220, 260, "Consumer", SLATE, "user", "#fafbfc")
    d.node(130, 98, "window", "Browser", "JupyterLab")
    d.zone(350, 20, 380, 260, "Your ComputeMesh server", BLUE, "mesh", "#f6f9ff")
    d.node(445, 98, "policy", "Session check", "owner, job running")
    d.node(635, 98, "relay", "Relay", "HTTP and WebSocket")
    d.zone(820, 20, 280, 260, "Provider company", SLATE, "server", "#fafbfc")
    d.node(890, 98, "chip", "Agent", "connects\noutwards only", NAVY)
    d.zone(958, 66, 124, 178, "Isolated", NAVY, "lock", "#f5f7fa", "5 4")
    d.node(1020, 114, "notebook", "Notebook", "no network", NAVY)
    d.line([(161, 125), (414, 125)], both=True)
    d.line([(476, 125), (604, 125)], both=True)
    d.line([(859, 125), (666, 125)])
    d.line([(921, 141), (989, 141)], NAVY)
    d.step(295, 125, 1), d.step(775, 125, 2), d.step(946, 141, 3)
    d.legend(316, ["The notebook has its own web address and a private session.", "The agent opens a connection for each browser connection.",
                   "The agent joins it to the notebook inside the isolated environment."], 1)
    d.save()


def hosting():
    d = Diagram("arch-hosting", 520, "Hosting on one server: a proxy in front of the server and sign-in, separate databases, and encrypted backups")
    d.node(100, 120, "user", "People", "browser, CLI", SLATE)
    d.node(100, 262, "chip", "Machines", "agents", NAVY)
    d.zone(230, 20, 590, 400, "Your server", BLUE, "server", "#f6f9ff")
    d.node(320, 192, "policy", "Proxy", "HTTPS certificates")
    d.node(520, 82, "api", "ComputeMesh", "app, API, scheduler")
    d.node(520, 290, "key", "Keycloak", "sign-in")
    d.node(720, 82, "db", "Database", "computemesh", SLATE)
    d.node(720, 290, "db", "Database", "keycloak", SLATE)
    d.zone(900, 20, 200, 230, "Off the server", TEAL, "archive", "#f3faf9")
    d.node(1000, 88, "bucket", "Object storage", "encrypted backups", TEAL)
    d.zone(900, 280, 200, 140, "Offline, with you", SLATE, "lock", "#fafbfc")
    d.node(1000, 318, "key", "Backup key", "opens the backups", SLATE)
    d.line([(131, 147), (190, 147), (190, 210), (289, 210)])
    d.line([(131, 289), (190, 289), (190, 228), (289, 228)])
    d.line([(351, 210), (420, 210), (420, 109), (489, 109)])
    d.line([(351, 228), (420, 228), (420, 317), (489, 317)])
    d.line([(551, 109), (689, 109)], SLATE)
    d.line([(551, 317), (689, 317)], SLATE)
    d.line([(820, 196), (860, 196), (860, 115), (969, 115)], TEAL, width=2.6)
    d.step(190, 178, 1), d.step(190, 258, 1), d.step(620, 109, 2), d.step(620, 317, 2), d.step(860, 160, 3)
    d.legend(458, ["Only ports 80 and 443 are open.", "Each service has its own login and cannot open the other's database.",
                   "Every night, a backup is encrypted before it leaves the server."])
    d.save()


def roles():
    d = Diagram("arch-roles", 500, "The three roles: the operator runs ComputeMesh and connects consumers, who run jobs, with providers, who share hardware. Job files go directly between consumer and provider")
    for x, y, i, name, sub, color, points in (
            (395, 20, "mesh", "Operator", "Runs ComputeMesh, connects both sides", BLUE,
             ("Approves companies and their offers", "Matches jobs with machines", "Enforces the agreement", "Measures use and keeps the billing")),
            (20, 250, "user", "Consumer", "Needs computing power", SLATE,
             ("Requests access to a provider", "Chooses a machine and runs jobs", "Decides which data to send", "Pays for the time used")),
            (770, 250, "server", "Provider", "Owns the hardware", SLATE,
             ("Shares GPU, CPU, memory and disk", "Sets the price and the conditions", "Accepts or declines each consumer", "Earns when its machines are used"))):
        d.rect(x, y, 330, 200, "#f6f9ff" if color == BLUE else "#fafbfc", color, 4, width=1.6)
        d.icon(x + 20, y + 20, 44, i, color)
        d.text(x + 78, y + 39, name, 18, INK, 700)
        d.text(x + 78, y + 59, sub, 12.5, MUTED)
        d.points(x + 27, y + 98, points, color)
    d.line([(185, 250), (185, 120), (395, 120)], both=True, width=2.2)
    d.line([(935, 250), (935, 120), (725, 120)], both=True, width=2.2)
    for x, a, b in ((288, "Account, requests,", "jobs and credit"), (832, "Machines, price", "and conditions")):
        d.text(x, 86, a, 13, MUTED, 400, "middle")
        d.text(x, 104, b, 13, MUTED, 400, "middle")
    d.line([(350, 350), (770, 350)], TEAL, True, width=3)
    d.text(560, 334, "Direct: job files and SSH", 14, TEAL, 650, "middle")
    d.text(560, 376, "On computemesh.io, job files do not pass through the operator.", 12.5, MUTED, 400, "middle")
    d.text(560, 394, "They move between the consumer's storage and the machine.", 12.5, MUTED, 400, "middle")
    d.text(560, 482, "One company can be both a consumer and a provider.", 13, MUTED, 400, "middle")
    d.save()


# Smaller pictures, for pages with a normal text column. They are 760 wide.
S = 760


def paths(name, label, rows, foot=""):
    """Numbered cards from left to right, one row for each path: (title, colour, ((icon, title, text), ...))."""
    def lines(card, n):
        w = (S - 28 - 26 * (n - 1)) / n
        return 17 * wrapped(card[1], w - 20, 14, 650) + 16 * wrapped(card[2], w - 22)
    high, y = 78 + max(lines(c, len(cards)) for _, _, cards in rows for c in cards), 14
    height = sum((34 if title else 0) + high + 18 for title, _, _ in rows) + (28 if foot else 0) + 10
    d = Diagram(name, height, label, S)
    for title, color, cards in rows:
        if title:
            d.text(14, y + 18, title, 14.5, color, 700)
            y += 34
        gap = 26
        w = (S - 28 - gap * (len(cards) - 1)) / len(cards)
        for i, (icon, head, text) in enumerate(cards):
            x = 14 + i * (w + gap)
            d.rect(x, y, w, high, "#fff", LINE)
            d.rect(x, y, w, 4, color, color, 2)
            d.icon(x + 14, y + 18, 36, icon, color)
            d.step(x + w - 22, y + 30, i + 1)
            n = d.para(x + 14, y + 76, head, w - 20, 14, INK, 650, gap=17)
            d.para(x + 14, y + 78 + 17 * n, text, w - 22)
            if i:
                d.line([(x - gap, y + high / 2), (x, y + high / 2)], color)
        y += high + 18
    if foot:
        d.text(S / 2, y + 10, foot, 12.5, MUTED, 400, "middle")
    d.save()


def columns(name, label, cols, foot=""):
    """Things side by side: (icon, title, sub, colour, points)."""
    longest = max(len(c[4]) for c in cols)
    height = 92 + longest * 25 + (34 if foot else 14)
    d = Diagram(name, height, label, S)
    w = (S - 28 - 14 * (len(cols) - 1)) / len(cols)
    for i, (icon, title, sub, color, items) in enumerate(cols):
        x = 14 + i * (w + 14)
        d.rect(x, 14, w, 78 + longest * 25, "#fff", LINE)
        d.rect(x, 14, w, 4, color, color, 2)
        d.icon(x + 14, 32, 38, icon, color)
        d.text(x + 62, 48, title, 14.5, INK, 650)
        d.text(x + 62, 66, sub, 12, MUTED)
        d.points(x + 19, 102, items, color, 25, 12.5)
    if foot:
        d.text(S / 2, height - 12, foot, 12.5, MUTED, 400, "middle")
    d.save()


def tree(name, label, questions, last, foot=""):
    """Questions from top to bottom. "Yes" leads right to an answer (icon, title, text, colour), "No" to the next question."""
    height = len(questions) * 96 + 88 + (28 if foot else 0)
    d = Diagram(name, height, label, S)

    def answer(y, a):
        icon, title, text, color = a
        d.rect(430, y, 316, 66, "#fff", color, width=1.6)
        d.icon(444, y + 14, 38, icon, color)
        d.text(494, y + 28, title, 14.5, INK, 650)
        d.text(494, y + 47, text, 12.5, MUTED)
    for i, (q, a) in enumerate(questions):
        y = 14 + i * 96
        d.rect(14, y, 316, 66, "#f6f9ff", BLUE, 33)
        n = len(textwrap.wrap(q, 38))
        for j, t in enumerate(textwrap.wrap(q, 38)):
            d.text(172, y + 38 - (n - 1) * 9 + j * 18, t, 14, INK, 600, "middle")
        d.line([(330, y + 33), (430, y + 33)])
        d.text(374, y + 25, "Yes", 13, BLUE, 700, "middle")
        answer(y, a)
        if i < len(questions) - 1:
            d.line([(172, y + 66), (172, y + 96)], SLATE)
        else:
            d.line([(172, y + 66), (172, y + 129), (430, y + 129)], SLATE)
        d.text(182, y + 86, "No", 13, SLATE, 700)
    answer(14 + len(questions) * 96, last)
    if foot:
        d.text(S / 2, height - 12, foot, 12.5, MUTED, 400, "middle")
    d.save()


def first_job():
    d = Diagram("first-job", 470, "Six steps from first contact to first job, and what the provider, the operator and the consumer do in each")
    lanes = {"p": (54, "Provider", "server", NAVY), "o": (190, "Operator", "mesh", BLUE), "c": (326, "Consumer", "user", TEAL)}
    for y, name, icon, color in lanes.values():
        d.rect(20, y, 1080, 120, "#fafbfc", LINE, 6)
        d.icon(34, y + 24, 40, icon, color)
        d.text(34, y + 88, name, 14, color, 700)
    x = lambda col: 126 + (col - 1) * 163
    for col in range(1, 7):
        d.step(x(col) + 74, 30, col)
    cards = {("p", 1): ("Adds a machine", "and sets its price"), ("p", 2): ("Publishes a profile", "what it offers"), ("o", 2): ("Reviews it", "then others see it"),
             ("c", 3): ("Requests access", "accepts the terms"), ("p", 3): ("Accepts", "now they are partners"), ("c", 4): ("Runs a job", "task, file and size"),
             ("p", 4): ("The machine works", "isolated from the rest"), ("c", 5): ("Gets the result", "in its own storage"), ("p", 5): ("Machine is free", "for the next job"),
             ("c", 6): ("Pays", "for the time used"), ("o", 6): ("Keeps the fee", "and the records"), ("p", 6): ("Earns", "the price minus the fee")}
    for (lane, col), (a, b) in cards.items():
        y, _, _, color = lanes[lane]
        d.rect(x(col), y + 28, 148, 64, "#fff", color, 6, width=1.5)
        d.text(x(col) + 74, y + 56, a, 13.5, INK, 650, "middle")
        d.text(x(col) + 74, y + 75, b, 12, MUTED, 400, "middle")
    d.line([(x(1) + 148, 114), (x(2), 114)], NAVY)
    d.line([(x(2) + 74, 146), (x(2) + 74, 218)], NAVY)
    d.line([(x(2) + 148, 250), (x(3) - 0, 250), (x(3) + 20, 250), (x(3) + 20, 354)], BLUE)
    d.line([(x(3) + 74, 354), (x(3) + 74, 146)], TEAL)
    d.line([(x(3) + 120, 146), (x(3) + 120, 300), (x(4) + 30, 300), (x(4) + 30, 354)], NAVY)
    d.line([(x(4) + 74, 354), (x(4) + 74, 146)], TEAL)
    d.line([(x(4) + 120, 146), (x(4) + 120, 300), (x(5) + 74, 300), (x(5) + 74, 354)], TEAL, width=3)
    d.line([(x(4) + 148, 114), (x(5), 114)], NAVY)
    d.line([(x(5) + 148, 386), (x(6), 386)], TEAL)
    d.line([(x(6) + 74, 354), (x(6) + 74, 282)], TEAL)
    d.line([(x(6) + 74, 218), (x(6) + 74, 146)], BLUE)
    d.save()


def ports():
    d = Diagram("provider-ports", 430, "Which connections a shared server needs: outgoing HTTPS always, one incoming port only for SSH and web apps, and port 26170 only between the provider's own servers", S)
    d.zone(270, 14, 220, 280, "Your server", NAVY, "server", "#f5f7fa")
    d.node(380, 112, "chip", "Agent", "runs the jobs", NAVY)
    d.node(90, 40, "mesh", "ComputeMesh", "jobs and status")
    d.node(90, 186, "archive", "Image registries", "and storage", TEAL)
    d.node(670, 40, "terminal", "SSH and web apps", "people from outside", SLATE)
    d.node(670, 186, "cluster", "Your other servers", "private network", SLATE)
    d.line([(270, 67), (121, 67)])
    d.line([(270, 213), (121, 213)], TEAL, width=2.6)
    d.text(196, 57, "TCP 443", 13, BLUE, 650, "middle")
    d.text(196, 203, "TCP 443", 13, TEAL, 650, "middle")
    d.line([(639, 67), (490, 67)], SLATE, dash="6 5")
    d.text(564, 57, "one port, 22001", 13, SLATE, 650, "middle")
    d.line([(639, 213), (490, 213)], SLATE, True, dash="6 5")
    d.text(564, 203, "TCP 26170", 13, SLATE, 650, "middle")
    d.line([(24, 334), (60, 334)], BLUE, width=2.4)
    d.text(72, 339, "Always needed, and only outgoing. DNS on port 53 too.", 13.5, INK)
    d.line([(24, 364), (60, 364)], SLATE, dash="6 5", width=2.4)
    d.text(72, 369, "Only to offer SSH and web apps, on a port you choose, or to group your servers.", 13.5, INK)
    d.icon(31, 385, 22, "lock", RED)
    d.text(72, 401, "Port 22, your own SSH, is never used.", 13.5, INK)
    d.save()


def takeback():
    d = Diagram("take-back", 330, "The two minutes after a provider takes a machine back: the program is warned, its volume is saved, the job stops and starts again on another machine", S)
    d.text(14, 30, "The provider takes the machine back: what happens to a Spot job", 14.5, INK, 700)
    y = 96
    d.rect(60, y - 8, 330, 16, "#dbe6fb", BLUE, 8)
    d.rect(390, y - 8, 110, 16, "#d5ece9", TEAL, 0)
    d.rect(500, y - 8, 200, 16, "#eef1f5", LINE, 8)
    for x, t, color in ((60, "0:00", BLUE), (390, "20 to 75 s before", TEAL), (500, "2:00", RED), (660, "later", SLATE)):
        d.over.append(f'<circle cx="{x}" cy="{y}" r="8" fill="{color}" stroke="#fff" stroke-width="2"/>')
        d.text(x, y - 20, t, 13, color, 700, "middle")
    d.text(225, y + 4, "countdown, seen by both companies", 11.5, NAVY, 600, "middle")
    for x, cx, icon, t, s, color in ((14, 60, "terminal", "Program is warned", "It gets SIGTERM and can save its progress", BLUE), (200, 390, "bucket", "Volume is saved", "The job stops, /data goes to your storage", TEAL),
                                     (386, 500, "chip", "Machine is free", "A job without a volume stops only now", RED), (572, 660, "relay", "Job starts again", "On another machine, with /data restored", SLATE)):
        d.rect(x, 162, 174, 124, "#fff", color, 6, width=1.4)
        d.line([(cx, y + 9), (cx, 134), (x + 87, 134), (x + 87, 162)] if cx != x + 87 else [(cx, y + 9), (cx, 162)], color, width=1.4, end=False)
        d.icon(x + 12, 174, 32, icon, color)
        d.text(x + 12, 228, t, 14, INK, 650)
        d.para(x + 12, 247, s, 152)
    d.text(S / 2, 314, "You pay nothing for the run that was cut short. If no other machine fits, the job waits.", 13, MUTED, 400, "middle")
    d.save()


def states():
    d = Diagram("job-states", 262, "The states of a job: pending, assigned, running, and then succeeded, failed or cancelled", S)
    def state(x, y, w, t, s, color, fill="#fff"):
        d.rect(x, y, w, 58, fill, color, 8, width=1.6)
        d.text(x + w / 2, y + 25, t, 14, color, 700, "middle")
        d.text(x + w / 2, y + 44, s, 12, MUTED, 400, "middle")
    state(14, 92, 150, "Pending", "waits for a machine", SLATE)
    state(206, 92, 150, "Assigned", "a machine took it", BLUE)
    state(398, 92, 150, "Running", "the time counts", BLUE, "#f6f9ff")
    state(596, 14, 150, "Succeeded", "the result is ready", TEAL)
    state(596, 92, 150, "Failed", "it ended with an error", RED)
    state(596, 170, 150, "Cancelled", "you stopped it", SLATE)
    d.line([(164, 121), (206, 121)]), d.line([(356, 121), (398, 121)])
    d.line([(548, 121), (596, 121)], RED)
    d.line([(548, 106), (572, 106), (572, 43), (596, 43)], TEAL)
    d.line([(548, 136), (572, 136), (572, 199), (596, 199)], SLATE)
    d.line([(473, 150), (473, 204), (89, 204), (89, 150)], SLATE, dash="6 5")
    d.text(281, 196, "machine lost or taken back", 13, SLATE, 650, "middle")
    d.text(281, 224, "The run is free, and the job tries again.", 12.5, MUTED, 400, "middle")
    d.save()


def together():
    d = Diagram("team-network", 366, "One job on three machines: they reach each other over an encrypted network of their own, and nobody else reaches them", S)
    d.zone(14, 14, 732, 270, "The provider's private network", SLATE, "server", "#fafbfc")
    d.zone(34, 58, 530, 208, "Your job", BLUE, "lock", "#f6f9ff", "5 4")
    for i in range(3):
        d.node(120 + i * 179, 122, "chip", f"node-{i + 1}", f"NODE_RANK {i}")
    d.line([(151, 149), (268, 149)], TEAL, True, width=3), d.line([(330, 149), (447, 149)], TEAL, True, width=3)
    d.line([(120, 118), (120, 100), (478, 100), (478, 118)], TEAL, True, width=3)
    d.text(299, 246, "encrypted, directly from machine to machine", 13, TEAL, 650, "middle")
    d.node(655, 122, "box", "Another job", "of another company", SLATE)
    d.line([(624, 149), (566, 149)], RED, dash="5 4", end=False)
    d.over.append(f'<path d="M586 139l20 20M606 139l-20 20" stroke="{RED}" stroke-width="3.4" stroke-linecap="round"/>')
    d.legend_at(28, 314, ["The same program starts on every machine, once all are connected.", "If one part fails, all of them stop. Save checkpoints."])
    d.save()


def volume():
    d = Diagram("volume", 262, "A volume: the first job saves /data to your storage, and the next job with the same volume name gets it back, on any machine", S)
    d.zone(14, 14, 200, 150, "Monday", NAVY, "chip", "#f5f7fa")
    d.node(114, 56, "box", "Job 1", "writes to /data", NAVY)
    d.zone(546, 14, 200, 150, "Tuesday", NAVY, "chip", "#f5f7fa")
    d.node(646, 56, "box", "Job 2", "finds /data again", NAVY)
    d.node(380, 56, "bucket", "Your storage", 'volume "training"', TEAL)
    d.line([(214, 83), (349, 83)], TEAL, width=3), d.line([(411, 83), (546, 83)], TEAL, width=3)
    d.text(281, 72, "saved at the end", 12.5, TEAL, 650, "middle"), d.text(478, 72, "restored first", 12.5, TEAL, 650, "middle")
    d.points(26, 200, ("The machines can be different ones, also from different providers.", "Not saved when you cancel the job, or when the machine fails: the last copy stays."), TEAL, 28)
    d.save()


def links():
    d = Diagram("storage-links", 300, "ComputeMesh makes short-lived links with your encrypted key; the machine uses them to read and write files directly in your storage", S)
    d.node(110, 160, "bucket", "Your storage", "you keep the files", TEAL)
    d.node(380, 24, "mesh", "ComputeMesh", "holds the key, encrypted")
    d.node(650, 160, "chip", "Machine", "never gets the key", NAVY)
    d.line([(110, 156), (110, 51), (349, 51)], SLATE)
    d.line([(411, 51), (650, 51), (650, 156)])
    d.line([(141, 187), (619, 187)], TEAL, True, width=3)
    d.text(380, 176, "input and result, directly", 13.5, TEAL, 650, "middle")
    d.step(230, 51, 1), d.step(530, 51, 2), d.step(230, 187, 3)
    d.text(230, 32, "bucket and key, once", 12.5, SLATE, 600, "middle"), d.text(530, 32, "links that expire", 12.5, BLUE, 600, "middle")
    d.text(380, 284, "A link opens only the files of one job. Shown: signal-only mode, as on computemesh.io.", 12.5, MUTED, 400, "middle")
    d.save()


def web_app():
    d = Diagram("web-app", 312, "Open app: ComputeMesh checks who you are and gives the browser a one-time link; the browser then talks straight to the app on the machine", S)
    d.node(90, 166, "window", "Your browser", "nothing to install", SLATE)
    d.node(370, 30, "mesh", "ComputeMesh", "checks who may open it")
    d.zone(450, 122, 296, 150, "The provider's machine", NAVY, "server", "#f5f7fa")
    d.node(526, 166, "policy", "Agent", "HTTPS, session", NAVY)
    d.node(670, 166, "globe", "Your app", "in the job", NAVY)
    d.line([(78, 166), (78, 46), (339, 46)])
    d.line([(339, 70), (102, 70), (102, 166)])
    d.line([(710, 122), (710, 57), (401, 57)], SLATE)
    d.line([(121, 193), (495, 193)], TEAL, True, width=3), d.line([(557, 193), (639, 193)], TEAL, True, width=3)
    d.text(215, 36, "Open app", 12.5, BLUE, 600, "middle"), d.text(215, 90, "a link that works once", 12.5, BLUE, 600, "middle")
    d.text(560, 46, "is this person still allowed?", 12.5, SLATE, 600, "middle")
    d.text(300, 182, "the app's traffic, over HTTPS", 13.5, TEAL, 650, "middle")
    d.step(118, 46, 1), d.step(290, 70, 2), d.step(170, 193, 3)
    d.text(S / 2, 298, "The link is valid for one minute. There is no public link.", 12.5, MUTED, 400, "middle")
    d.save()


def agent():
    d = Diagram("ai-agent", 284, "An always-on AI agent on your own machine calls a model service, and starts again when it ends", S)
    d.zone(14, 14, 400, 190, "Your own machine", NAVY, "server", "#f5f7fa")
    d.node(110, 72, "spark", "Your agent", "in a container", BLUE)
    d.node(300, 72, "relay", "Always on", "starts it again\nwhen it ends", SLATE)
    d.line([(141, 90), (269, 90)], SLATE), d.line([(269, 110), (141, 110)], BLUE)
    d.node(640, 24, "api", "Model service", "or any other API", TEAL)
    d.node(640, 140, "db", "Your systems", "what the machine reaches", SLATE)
    d.line([(414, 51), (609, 51)], TEAL, width=2.6), d.line([(414, 167), (609, 167)], SLATE)
    d.text(512, 41, "outgoing only", 12.5, TEAL, 650, "middle")
    d.text(S / 2, 268, "It cannot receive requests. On a partner's machine, jobs have no network, so agents run only on yours.", 12.5, MUTED, 400, "middle")
    d.save()


def rented_cluster():
    d = Diagram("rented-cluster", 214, "kubectl on your computer reaches the rented cluster through the ComputeMesh server, encrypted from end to end", S)
    d.node(90, 50, "terminal", "Your computer", "kubectl, mesh kube", SLATE)
    d.node(310, 50, "relay", "ComputeMesh", "passes it on, cannot read it")
    d.zone(440, 14, 306, 154, "The provider's machine", NAVY, "server", "#f5f7fa")
    d.node(505, 58, "chip", "Agent", "outgoing only", NAVY)
    d.node(660, 58, "cluster", "Your cluster", "own virtual machine", TEAL)
    d.line([(121, 77), (279, 77)], TEAL, width=3), d.line([(474, 77), (341, 77)], BLUE), d.line([(536, 85), (629, 85)], TEAL, width=3)
    d.text(S / 2, 198, "Self-hosted servers only, because the traffic passes through the server.", 12.5, MUTED, 400, "middle")
    d.save()


def money():
    d = Diagram("money", 238, "Who pays whom: the consumer pays for the time used, the operator keeps its fee and the provider earns the rest", S)
    d.node(100, 30, "user", "Consumer", "pays from its credit", SLATE)
    d.node(380, 30, "mesh", "Operator", "keeps the platform fee")
    d.node(660, 30, "server", "Provider", "earns the rest", TEAL)
    d.line([(131, 57), (349, 57)], SLATE, width=2.6), d.line([(411, 57), (629, 57)], TEAL, width=2.6)
    d.text(240, 44, "price × time used", 13.5, SLATE, 650, "middle"), d.text(520, 44, "price minus the fee", 13.5, TEAL, 650, "middle")
    d.rect(14, 154, 732, 68, "#f6f9ff", LINE)
    for x, a, b in ((136, "Before", "the most it can cost is held"), (380, "During", "each second counts, 1 minute at least"), (624, "After", "what was not used is released")):
        d.text(x, 182, a, 14, INK, 650, "middle"), d.text(x, 203, b, 12.5, MUTED, 400, "middle")
    d.save()


def departments():
    d = Diagram("departments", 372, "ComputeMesh on your own server: departments with their own accounts share machines, and each owner decides who may use them", S)
    d.zone(14, 14, 732, 300, "Your company", BLUE, "lock", "#fafcff")
    d.node(380, 52, "mesh", "Your ComputeMesh server", "you run it, you decide who joins")
    for x, name, icon, a, b, color in ((34, "Department A", "server", "owns GPU servers", "sets who may use them", NAVY), (277, "Department B", "user", "runs jobs", "was invited by A", TEAL), (520, "Department C", "user", "not invited", "does not see A's offer", SLATE)):
        d.rect(x, 206, 206, 84, "#fff", color, 6, width=1.5)
        d.icon(x + 14, 222, 40, icon, color)
        d.text(x + 66, 232, name, 14, INK, 650), d.text(x + 66, 252, a, 12.5, MUTED), d.text(x + 66, 269, b, 12.5, MUTED)
    d.line([(137, 206), (137, 79), (349, 79)], NAVY), d.line([(623, 206), (623, 79), (411, 79)], SLATE)
    d.line([(380, 206), (380, 164)], TEAL)
    d.line([(277, 250), (240, 250)], TEAL, width=3)
    d.text(S / 2, 342, "Example: A chose \"Only companies I invite\". With one account for the whole company, everybody shares every machine.", 12.5, MUTED, 400, "middle")
    d.save()


def layers():
    d = Diagram("layers", 330, "Who looks after what, from the data down to the server: consumer, provider and operator", S)
    for i, (icon, t, s, who) in enumerate((("archive", "Data and container image", "what a job contains, and what may leave the company", "C"), ("bucket", "Storage and its keys", "copies of results", "C"),
                                           ("lock", "Isolation of jobs", "supplied by the software, on a supported platform", "PO"), ("server", "Machine and its network", "updates, firewall, physical security", "P"),
                                           ("mesh", "ComputeMesh server", "updates, backups, sign-in, company approval", "O"))):
        y = 14 + i * 60
        color = {"C": TEAL, "P": NAVY, "O": BLUE, "PO": NAVY}[who]
        d.rect(14, y, 732, 52, "#fff", LINE)
        d.icon(26, y + 9, 34, icon, color)
        d.text(74, y + 22, t, 14, INK, 650), d.text(74, y + 40, s, 12.5, MUTED)
        x = 734
        for w in who[::-1]:
            name, c = {"C": ("Consumer", TEAL), "P": ("Provider", NAVY), "O": ("Operator", BLUE)}[w]
            x -= 88
            d.rect(x, y + 13, 80, 26, c, c, 13, top=True)
            d.text(x + 40, y + 30.5, name, 12.5, "#fff", 650, "middle")
    d.save()


def key_roles():
    d = Diagram("key-roles", 268, "The four roles of an access key: each one can do everything the smaller one can, and more", S)
    for i, (t, s, icon, color) in enumerate((("Viewer", "looks", "window", SLATE), ("Jobs", "runs and cancels jobs", "terminal", BLUE), ("Manager", "prices, sharing, checks and bookings", "schedule", NAVY), ("Admin", "partners, team, storage, keys", "key", RED))):
        h = 70 + i * 42
        x = 14 + i * 186
        d.rect(x, 222 - h, 174, h, "#fff", color, 6, width=1.6)
        d.icon(x + 12, 234 - h, 34, icon, color)
        d.text(x + 56, 256 - h, t, 14.5, INK, 700)
        for j in range(i):
            below = ("Viewer", "Jobs", "Manager")[i - 1 - j]
            d.rect(x + 12, 222 - h + 86 + j * 34 - (8 if i == 1 else 0), 150, 26, "#f1f5f9", "none", 5)
            d.text(x + 22, 222 - h + 103.5 + j * 34 - (8 if i == 1 else 0), f"+ all of {below}", 12.5, MUTED)
        d.text(x + 87, 242, s if len(s) < 28 else s[:s.rfind(" ", 0, 26)], 12, MUTED, 400, "middle")
        if len(s) >= 28:
            d.text(x + 87, 257, s[s.rfind(" ", 0, 26) + 1:], 12, MUTED, 400, "middle")
    d.save()


def simple():
    paths("start", "Getting started: the steps of a consumer and of a provider", (
        ("You need computing power", BLUE, (("bucket", "Connect storage", "your own bucket for files"), ("user", "Find a partner", "request access, they accept"), ("terminal", "Deploy a job", "task, file and size"), ("archive", "Get the result", "written to your bucket"))),
        ("You have idle machines", TEAL, (("server", "Add servers", "one command on each"), ("schedule", "Set a price", "per hour, you choose"), ("window", "Publish your offer", "the operator approves it"), ("policy", "Accept companies", "nothing runs before"))),
    ), "A company can do both.")
    paths("provider-path", "Sharing hardware in five steps", (("", TEAL, (("terminal", "Add servers", "one command"), ("policy", "Checked", "protection, network, test job"), ("schedule", "Set a price", "and your conditions"), ("user", "Choose who", "accept or invite"), ("db", "Earn", "price minus the fee"))),))
    paths("approve", "A new server needs approval", (("", TEAL, (("terminal", "Run the command", "on your server"), ("schedule", "It waits", "and shows a number, such as 482 913"), ("policy", "Compare", "the same number under Hardware?"), ("user", "Approve", "a company admin, signed in"), ("server", "Ready", "now it gets jobs"))),), "A stranger who has your command gets no further than waiting.")
    paths("provider-access", "Two ways to a partner: a company asks and you accept, or you invite and the company accepts", (
        ("A company asks you", BLUE, (("window", "It sees your offer", "and requests access"), ("policy", "You decide", "accept or decline"), ("terminal", "Partner", "it can run jobs"))),
        ("You invite a company", TEAL, (("key", "You enter its short name", "it is told once"), ("policy", "It decides", "accept or decline"), ("terminal", "Partner at once", "you do not answer again"))),
    ), 'With "Only companies I invite", all others do not see your offer at all.')
    paths("booking", "A booking from the offer to the end", (("", BLUE, (("window", "Choose the days", "1 day to 12 months"), ("schedule", "Pay or offer", "the start price, or name your own"), ("policy", "The provider answers", "by itself or in person, within 48 hours"), ("lock", "Yours alone", "as many jobs as you like"), ("db", "Paid by week", "offline time is paid back"))),))
    tree("choose", "Which one fits: booking, pod or job", (
        ("Do you need the machine for days, for you alone?", ("lock", "Booking", "1 day to 12 months, fixed price", TEAL)), ("Do you want to work on it by hand?", ("terminal", "Pod", "a shell, up to 24 hours", BLUE))),
        ("box", "Job", "runs by itself, up to 24 hours", NAVY), "Jobs and pods also run on a machine you booked, at no extra cost.")
    tree("protection", "Which protection a machine gets", (
        ("A Mac, or Linux with KVM?", ("lock", "Virtual machine for each job", "strongest, for all partners", TEAL)), ("Linux with Docker?", ("policy", "gVisor sandbox", "partners who accept this level", BLUE))),
        ("server", "Your own jobs only", "not shared with partners", SLATE), "The install command finds this out by itself.")
    paths("speech", "Speech to text: recording, job, transcript", (("", BLUE, (("bucket", "Recording", "audio file in your storage"), ("chip", "Speech to text", "on a machine with an NVIDIA card"), ("archive", "Transcript", "a plain text file, back in your storage"))),))
    paths("haystack", "Preparing documents for Haystack", (("", BLUE, (("archive", "Your files", "PDF, Word and text in a zip"), ("box", "The job", "reads, splits and embeds them"), ("bucket", "Result", "passages with embeddings, in your storage"), ("db", "Your store", "load them into Haystack"), ("spark", "Answers", "your own pipeline, always on"))),), "Only the job runs on another machine.")
    paths("script", "Python script: pack, run, result", (("", BLUE, (("terminal", "Write", "__main__.py opens the zip"), ("archive", "Pack", "script and data in job.zip"), ("box", "Run", "no network, no image of your own"), ("bucket", "Result", "what you write to /out/result"))),))
    paths("qwen", "Two ways to run Qwen", (
        ("Quick: the model is inside", TEAL, (("archive", "Your prompts", "one per line in a .txt file"), ("spark", "Answer prompts", "Qwen 2.5 with 0.5 billion parameters"), ("bucket", "Answers", "one JSON line for each"))),
        ("Larger: you bring the model", BLUE, (("bucket", "Model and prompts", "my-model.tar and prompts.jsonl"), ("chip", "Prompts with vLLM", "a machine with an NVIDIA card"), ("archive", "Answers", "one line per request"))),
    ), "Everything runs without a network, so no outside model service sees your prompts.")
    paths("sql", "Your data platform and ComputeMesh meet in your bucket", (("", TEAL, (("db", "Your data platform", "writes a table as a file"), ("bucket", "Your bucket", "holds the input"), ("chip", "Job", "runs the SQL"), ("bucket", "Your bucket", "holds the result"), ("db", "Your data platform", "loads it"))),))
    paths("confidential", "The five steps of a confidential job", (("", NAVY, (("lock", "Seal", "encrypted on your computer"), ("server", "Start", "a small virtual machine"), ("chip", "Prove", "the processor signs a report"), ("policy", "Check", "your computer compares it"), ("key", "Run", "only now it gets the key"))),), "In development and switched off. ComputeMesh cannot open the job or the key.")
    paths("agent-update", "How agents are updated", (("", NAVY, (("key", "Build and sign", "away from the server"), ("mesh", "Publish", "the server offers it"), ("schedule", "Check", "agents look every hour, between jobs"), ("policy", "Install", "only newer, and with your signature"))),))
    paths("api-job", "A job through the API", (("", BLUE, (("key", "Access key", "with the Jobs role"), ("api", "POST /v1/jobs", "the answer is the job's number"), ("schedule", "GET /v1/jobs/42", "ask until it is finished"), ("bucket", "Result", "in your storage"))),))
    columns("connect", "Three ways to connect other tools", (
        ("relay", "CI/CD", "GitHub, GitLab", BLUE, ("A runner for each build", "On your own machines", "Private repositories")),
        ("terminal", "Command line", "the mesh command", NAVY, ("Run and follow jobs", "Reach a rented cluster", "Good for scripts")),
        ("spark", "AI assistants", "over MCP", TEAL, ("Compare and test machines", "Run jobs, read results", "Book, if the key allows"))), "Each connection has its own key or token, which you can take back.")
    columns("ai-ways", "What you can do with AI on ComputeMesh", (
        ("spark", "Use a model", "embeddings, prompts", BLUE, ("Ready-made, or yours", "Input and result are files", "On partners' machines, or yours")),
        ("chip", "Train a model", "fine-tune, own script", TEAL, ("One or several machines", "Save your progress", "On partners' machines, or yours")),
        ("relay", "Run an agent", "once or always on", NAVY, ("May use the network", "Often needs no GPU", "On your own machines only"))))
    columns("try-ways", "Three ways to try ComputeMesh", (
        ("window", "Demo", "no setup", SLATE, ("Needs Go", "Jobs are simulated", "Nothing is kept")),
        ("box", "On your computer", "several minutes", BLUE, ("Needs Docker", "Real jobs, one account", "Only you can reach it")),
        ("globe", "Your own server", "for companies", TEAL, ("Needs a domain", "HTTPS and sign-in", "Several companies"))))
    columns("partner-stop", "Pause a company or stop sharing with it", (
        ("schedule", "Pause", "for a while", BLUE, ("No new jobs or bookings", "Agreed bookings go on", "You stay partners", "Resume at any time")),
        ("lock", "Stop sharing", "for good", SLATE, ("No new jobs or bookings", "Any booking must be over first", "The partnership ends", "The company has to ask again"))), "Either way you choose: running jobs finish, or stop after 2 minutes.")
    columns("fits", "What fits ComputeMesh and what does not", (
        ("policy", "A good fit", "work with a beginning and an end", TEAL, ("Documents, data, audio, video", "Prompts and fine-tuning", "Your own scripts and containers", "Work by hand, for hours")),
        ("filter", "Not today", "use something else", SLATE, ("Websites that must stay up", "Databases that keep data", "Highly sensitive data", "Training large models from scratch"))))


for draw in (overview, data, job, network, placement, ssh, session, hosting, roles, first_job, ports, takeback, states, together, volume, links,
             web_app, agent, rented_cluster, money, departments, layers, key_roles, simple):
    draw()
