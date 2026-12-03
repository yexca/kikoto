# Unreleased

<details>
<summary><strong>Interface</strong></summary>

- Every Appearance style offers a **Custom** color beside its own accents: a
  hue slider whose hue the style turns into its own light and dark accent,
  keeping the style's saturation and text color and darkening or lightening
  only as far as the text on it needs to stay readable.

</details>

<details>
<summary><strong>Metadata and scans</strong></summary>

- A paused folder watcher no longer walks the library or holds watches, so a
  container that starts with both automatic scans off reads no library
  folders. Turning the watcher on does not scan for the changes made while it
  was off.
- In storage pool mode the folder watcher skips offline pools, as scans do,
  and starts watching a pool within a minute of it being mounted, without
  scanning it.

</details>
