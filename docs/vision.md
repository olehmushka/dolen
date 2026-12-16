# Vision

Dolen is quiet home power and network monitoring: hidden until it matters.

A small hub at home (Raspberry Pi with a UPS HAT, running the Rust agent) watches the network, and cheap ESP32 power nodes with CT clamps watch the mains. When power or internet fails, the hub still has battery to raise the alert. The rest of the time, Dolen stays silent.
