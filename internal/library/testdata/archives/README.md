# Synthetic archive fixtures

`game.7z` and `game.rar` contain only a 102400-byte `game.iso` made by repeating
`Synthetic NCade archive fixture. Not a real game.` plus LF 2048 times, and a
29-byte README. These are test text, not playable games or copyrighted ROMs.

The image SHA-256 is
`059baba56abc08d91a8661c449cb778be7a5e86565659199f63d84c8e0d91963`.

Created with 7-Zip 26.06 (`7zr a -t7z -mx=5`) and the installed WinRAR CLI
(`rar a -ma5 -m5 -ep`). Test runs use Go decoders and need neither program.
Tar+gzip fixtures are generated in memory by the tests.
