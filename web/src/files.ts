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
