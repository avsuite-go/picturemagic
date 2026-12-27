# Technical details of `cipher`

`Encipher` does the same as the option `-encipher`:

1. The first half of the key and the number of pixels give a SHA-256 checksum. Its first 16 bytes are the start of a counter.
2. The second half of the key is the key for AES. It gets a length of 128, 192 or 256 bits.
3. AES in the counter mode makes a sequence of bytes. Each row of the image starts with a new block.
4. The samples become integers with the depth of the image. The function combines their bytes with the sequence.

`Decipher` does the same steps again.

This method has limits, which come from ImageMagick:

- The same key and the same number of pixels always give the same sequence. A person who has two such images can remove the sequence and
  see the difference between the images. Use a different key for each image.
- The method does not find changes to the file.
- A format with loss, such as JPEG, destroys the image.
