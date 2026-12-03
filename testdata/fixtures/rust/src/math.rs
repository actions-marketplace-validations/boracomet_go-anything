//! Arithmetic with Rust's two error paths: a `Result` and a panic.

/// The sum of two `i32`: panics on overflow, as Rust's arithmetic does in a debug build.
pub fn checked_sum(a: i32, b: i32) -> i32 {
    a + b
}

/// The mean of the values, or an error for none.
pub fn mean(xs: &[f64]) -> Result<f64, String> {
    if xs.is_empty() {
        return Err("mean of no values".to_string());
    }
    Ok(xs.iter().sum::<f64>() / xs.len() as f64)
}

/// The level named by a digit from 0 to 9.
pub fn parse_level(s: &str) -> Result<u8, String> {
    let level: u8 = s.trim().parse().map_err(|_| format!("not a level: {s:?}"))?;
    if level > 9 {
        return Err(format!("level {level} is above 9"));
    }
    Ok(level)
}

/// a / b, rounded toward zero: panics on a zero divisor, and on i64::MIN / -1 (overflow).
pub fn divide(a: i64, b: i64) -> i64 {
    if b == 0 {
        panic!("division by zero");
    }
    a / b
}

/// Kept in Rust: generic.
pub fn largest<T: PartialOrd + Copy>(xs: &[T]) -> Option<T> {
    xs.iter().copied().fold(None, |m, x| match m {
        Some(y) if y >= x => Some(y),
        _ => Some(x),
    })
}
