#!/usr/bin/env python3
import re
import sys

import ddddocr


def main() -> int:
    image = sys.stdin.buffer.read()
    if not image.startswith(b"\xff\xd8\xff"):
        return 1

    for beta in (False, True):
        ocr = ddddocr.DdddOcr(show_ad=False, beta=beta)
        answer = ocr.classification(image).strip()
        if re.fullmatch(r"[A-Za-z0-9]{4}", answer):
            print(answer)
            return 0

    return 3


if __name__ == "__main__":
    sys.exit(main())
