# SPI terminal demo

[spi-flash.svg](spi-flash.svg) illustrates downloading and verifying the pinned
public vendor loader, restoring it, flashing our 2 GiB firmware, and optional
rollback. [spi-flash.txt](spi-flash.txt) contains the copyable commands and
condensed example output. Run each command block manually in the same board
root shell; wait for successful verification before continuing.

The initial inspection comes from the reported tools 2.0 board read. The write
sequence is illustrative, not a hardware recording. The public vendor loader
is not an exact copy of this board's private original chip image. Timing is
accelerated and does not represent download or programming duration.

Regenerate the SVG after editing the transcript:

```sh
python3 docs/demo/render-svg.py
```

The renderer uses Python's standard library and executes no transcript
commands. The SVG contains text, CSS animation and no external assets or
JavaScript. It displays a static overview when reduced motion is requested.
Open the SVG directly and hover over it to pause the animation while reading.
The adjacent transcript and the main README provide the full download URL,
SHA256 and commands in selectable text.
