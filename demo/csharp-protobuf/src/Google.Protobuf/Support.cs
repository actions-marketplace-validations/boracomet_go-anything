#region Copyright notice and license
// Protocol Buffers - Google's data interchange format
// Copyright 2008 Google Inc.  All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file or at
// https://developers.google.com/open-source/licenses/bsd
#endregion

// What CodedOutputStream.ComputeSize.cs needs from the rest of Google.Protobuf, and no more:
// Utf8Encoding, EncodeZigZag32 and EncodeZigZag64 are copied from WritingPrimitives.cs (v36.2)
// as they are there. IMessage and ByteString are stand-ins written for this demo (go-anything),
// with only the members the unit reads: the methods that take them stay in C#.

using System.Text;

namespace Google.Protobuf
{
    internal static class WritingPrimitives
    {
        internal static Encoding Utf8Encoding => Encoding.UTF8;  // allows JIT to devirtualize

        public static uint EncodeZigZag32(int n)
        {
            // Note:  the right-shift must be arithmetic
            return (uint)((n << 1) ^ (n >> 31));
        }

        public static ulong EncodeZigZag64(long n)
        {
            return (ulong)((n << 1) ^ (n >> 63));
        }
    }

    // Stand-in: the real IMessage also merges, writes and describes a message.
    public interface IMessage
    {
        int CalculateSize();
    }

    // Stand-in: the real ByteString is an immutable array of bytes with many more members.
    public sealed class ByteString
    {
        public int Length => 0;
    }
}
