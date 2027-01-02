// Files picked in an <input type="file">. A browser fires no change event when
// the same file is picked again while the input still holds it, so the input
// is cleared once its files are taken: picking the same file twice reads it
// twice (a file edited in between, or a pick undone in the page).

/** The part of an <input type="file"> takeFiles needs. */
export interface FilePicker {
  files: FileList | ArrayLike<File> | null;
  value: string;
}

/** The files picked, then the input cleared so the next pick always fires. */
export function takeFiles(input: FilePicker): File[] {
  const files = input.files ? Array.from(input.files) : [];
  input.value = "";
  return files;
}

/** The depth in metres, to the centimetre, that keeps a floor plan picture's
 * proportions at this width. Fails if the browser can't read the file as a picture.
 * createImageBitmap reads the file itself: an <img> would need a blob: URL,
 * which the Content-Security-Policy doesn't allow. */
export async function planDepth(file: Blob, width: number): Promise<number> {
  const img = await createImageBitmap(file);
  const depth = Math.round((width * img.height * 100) / img.width) / 100;
  img.close();
  return depth;
}
