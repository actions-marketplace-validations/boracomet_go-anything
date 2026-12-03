//! A small library to port: sums that overflow, averages that fail, words and their counts.

pub mod math;
pub mod text;
#[allow(dead_code)]
mod private;

pub use text::word_count;
