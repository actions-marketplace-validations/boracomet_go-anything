import sys


def main(args):
    if len(args) == 2 and args[0] == "hello":
        print(f"hello, {args[1]}")
        return 0
    if len(args) == 3 and args[0] == "add":
        try:
            print(int(args[1]) + int(args[2]))
        except ValueError:
            print("error: not a number", file=sys.stderr)
            return 2
        return 0
    print("usage: greet hello NAME | greet add A B", file=sys.stderr)
    return 2


sys.exit(main(sys.argv[1:]))
