using System;
using System.Collections.Generic;

namespace Acme
{
    public static class Fx
    {
        public static void SortInPlace(List<int> xs) { xs.Sort(); }
        public static int Say(string s) { Console.WriteLine(s); return s.Length; }
    }
}
